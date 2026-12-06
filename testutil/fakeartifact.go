package testutil

import (
	"context"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"sync"

	"google.golang.org/adk/v2/artifact"
	"google.golang.org/genai"
)

// Compile-time interface check.
var _ artifact.Service = (*FakeArtifactService)(nil)

// artifactKey uniquely identifies an artifact by app, user, session, and
// filename.
type artifactKey struct {
	AppName, UserID, SessionID, FileName string
}

// fakeArtifactVersion is one stored artifact version.
type fakeArtifactVersion struct {
	part           *genai.Part
	customMetadata map[string]any
}

// FakeArtifactService implements artifact.Service for testing.
// It stores artifacts in-memory with version tracking and records Save and
// Load calls.
//
// Versions are zero-based. Deleting a version does not renumber the remaining
// versions.
//
// Thread-safe.
type FakeArtifactService struct {
	mu        sync.RWMutex
	artifacts map[artifactKey]map[int64]fakeArtifactVersion // key -> version -> entry
	saves     []*artifact.SaveRequest
	loads     []*artifact.LoadRequest
}

// NewFakeArtifactService creates a FakeArtifactService.
func NewFakeArtifactService() *FakeArtifactService {
	return &FakeArtifactService{
		artifacts: make(map[artifactKey]map[int64]fakeArtifactVersion),
	}
}

// PreloadArtifact adds an artifact for test setup (bypasses Save).
// User-scoped filenames (prefixed with "user:") are stored with SessionID
// "user", matching the behaviour of Save and Load. The first preloaded version
// is version zero, and repeated preloads allocate max(existing)+1.
func (f *FakeArtifactService) PreloadArtifact(appName, userID, sessionID, filename string, part *genai.Part) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if strings.HasPrefix(filename, "user:") {
		sessionID = "user"
	}
	key := artifactKey{AppName: appName, UserID: userID, SessionID: sessionID, FileName: filename}
	versions := f.artifacts[key]
	if versions == nil {
		versions = make(map[int64]fakeArtifactVersion)
		f.artifacts[key] = versions
	}
	versions[nextArtifactVersion(versions)] = fakeArtifactVersion{
		part:           part,
		customMetadata: make(map[string]any),
	}
}

// nextArtifactVersion returns the next zero-based version. Versions are never
// reused after deletion, so the next version is max(existing)+1 even when the
// existing versions contain gaps.
func nextArtifactVersion(versions map[int64]fakeArtifactVersion) int64 {
	latest := int64(-1)
	for version := range versions {
		if version > latest {
			latest = version
		}
	}
	return latest + 1
}

// latestArtifactVersion returns the highest version in a non-empty version
// map.
func latestArtifactVersion(versions map[int64]fakeArtifactVersion) int64 {
	latest := int64(-1)
	for version := range versions {
		if version > latest {
			latest = version
		}
	}
	return latest
}

// Save implements artifact.Service.
func (f *FakeArtifactService) Save(ctx context.Context, req *artifact.SaveRequest) (*artifact.SaveResponse, error) {
	if err := req.Validate(); err != nil {
		return nil, fmt.Errorf("request validation failed: %w", err)
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	f.saves = append(f.saves, req)

	sessionID := req.SessionID
	if strings.HasPrefix(req.FileName, "user:") {
		sessionID = "user"
	}

	key := artifactKey{AppName: req.AppName, UserID: req.UserID, SessionID: sessionID, FileName: req.FileName}
	versions := f.artifacts[key]
	if versions == nil {
		versions = make(map[int64]fakeArtifactVersion)
		f.artifacts[key] = versions
	}
	customMetadata := make(map[string]any, len(req.CustomMetadata))
	for key, value := range req.CustomMetadata {
		customMetadata[key] = fmt.Sprint(value)
	}
	nextVersion := nextArtifactVersion(versions)
	versions[nextVersion] = fakeArtifactVersion{part: req.Part, customMetadata: customMetadata}

	return &artifact.SaveResponse{Version: nextVersion}, nil
}

// Load implements artifact.Service.
func (f *FakeArtifactService) Load(ctx context.Context, req *artifact.LoadRequest) (*artifact.LoadResponse, error) {
	if err := req.Validate(); err != nil {
		return nil, fmt.Errorf("request validation failed: %w", err)
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	f.loads = append(f.loads, req)

	sessionID := req.SessionID
	if strings.HasPrefix(req.FileName, "user:") {
		sessionID = "user"
	}

	key := artifactKey{AppName: req.AppName, UserID: req.UserID, SessionID: sessionID, FileName: req.FileName}
	versions, ok := f.artifacts[key]
	if !ok || len(versions) == 0 {
		return nil, fmt.Errorf("artifact not found: %w", fs.ErrNotExist)
	}

	if req.Version != nil {
		entry, ok := versions[*req.Version]
		if !ok {
			return nil, fmt.Errorf("artifact version not found: %w", fs.ErrNotExist)
		}
		return &artifact.LoadResponse{Part: entry.part}, nil
	}

	return &artifact.LoadResponse{Part: versions[latestArtifactVersion(versions)].part}, nil
}

// Delete implements artifact.Service.
func (f *FakeArtifactService) Delete(ctx context.Context, req *artifact.DeleteRequest) error {
	if err := req.Validate(); err != nil {
		return fmt.Errorf("request validation failed: %w", err)
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	sessionID := req.SessionID
	if strings.HasPrefix(req.FileName, "user:") {
		sessionID = "user"
	}

	key := artifactKey{AppName: req.AppName, UserID: req.UserID, SessionID: sessionID, FileName: req.FileName}

	if req.Version != nil {
		versions, ok := f.artifacts[key]
		if ok {
			delete(versions, *req.Version)
			if len(versions) == 0 {
				delete(f.artifacts, key)
			}
		}
		return nil
	}

	delete(f.artifacts, key)
	return nil
}

// List implements artifact.Service.
func (f *FakeArtifactService) List(ctx context.Context, req *artifact.ListRequest) (*artifact.ListResponse, error) {
	if err := req.Validate(); err != nil {
		return nil, fmt.Errorf("request validation failed: %w", err)
	}

	f.mu.RLock()
	defer f.mu.RUnlock()

	files := make(map[string]bool)
	for key, versions := range f.artifacts {
		if key.AppName == req.AppName && key.UserID == req.UserID && key.SessionID == req.SessionID && len(versions) > 0 {
			files[key.FileName] = true
		}
	}

	// Also include user-scoped artifacts.
	userKey := "user"
	for key, versions := range f.artifacts {
		if key.AppName == req.AppName && key.UserID == req.UserID && key.SessionID == userKey && len(versions) > 0 {
			files[key.FileName] = true
		}
	}

	filenames := make([]string, 0, len(files))
	for name := range files {
		filenames = append(filenames, name)
	}
	sort.Strings(filenames)

	return &artifact.ListResponse{FileNames: filenames}, nil
}

// Versions implements artifact.Service.
func (f *FakeArtifactService) Versions(ctx context.Context, req *artifact.VersionsRequest) (*artifact.VersionsResponse, error) {
	if err := req.Validate(); err != nil {
		return nil, fmt.Errorf("request validation failed: %w", err)
	}

	f.mu.RLock()
	defer f.mu.RUnlock()

	sessionID := req.SessionID
	if strings.HasPrefix(req.FileName, "user:") {
		sessionID = "user"
	}

	key := artifactKey{AppName: req.AppName, UserID: req.UserID, SessionID: sessionID, FileName: req.FileName}
	versions, ok := f.artifacts[key]
	if !ok || len(versions) == 0 {
		return nil, fmt.Errorf("artifact not found: %w", fs.ErrNotExist)
	}

	versionNums := make([]int64, 0, len(versions))
	for version := range versions {
		versionNums = append(versionNums, version)
	}
	sort.Slice(versionNums, func(i, j int) bool { return versionNums[i] < versionNums[j] })

	return &artifact.VersionsResponse{Versions: versionNums}, nil
}

// GetArtifactVersion implements artifact.Service.
func (f *FakeArtifactService) GetArtifactVersion(ctx context.Context, req *artifact.GetArtifactVersionRequest) (*artifact.GetArtifactVersionResponse, error) {
	if err := req.Validate(); err != nil {
		return nil, fmt.Errorf("request validation failed: %w", err)
	}

	f.mu.RLock()
	defer f.mu.RUnlock()

	sessionID := req.SessionID
	if strings.HasPrefix(req.FileName, "user:") {
		sessionID = "user"
	}

	key := artifactKey{AppName: req.AppName, UserID: req.UserID, SessionID: sessionID, FileName: req.FileName}
	versions, ok := f.artifacts[key]
	if !ok || len(versions) == 0 {
		return nil, fmt.Errorf("artifact not found: %w", fs.ErrNotExist)
	}

	var version int64
	if req.Version != nil {
		version = *req.Version
	} else {
		version = latestArtifactVersion(versions)
	}
	entry, ok := versions[version]
	if !ok {
		return nil, fmt.Errorf("artifact version not found: %w", fs.ErrNotExist)
	}

	mimeType := "text/plain"
	if entry.part != nil && entry.part.InlineData != nil {
		mimeType = entry.part.InlineData.MIMEType
	}
	customMetadata := make(map[string]any, len(entry.customMetadata))
	for key, value := range entry.customMetadata {
		customMetadata[key] = value
	}

	return &artifact.GetArtifactVersionResponse{
		ArtifactVersion: &artifact.ArtifactVersion{
			Version:        version,
			MimeType:       mimeType,
			CustomMetadata: customMetadata,
		},
	}, nil
}

// SaveCount returns the number of Save calls.
func (f *FakeArtifactService) SaveCount() int {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return len(f.saves)
}

// LoadCount returns the number of Load calls.
func (f *FakeArtifactService) LoadCount() int {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return len(f.loads)
}

// LastSave returns the most recent SaveRequest, or nil.
func (f *FakeArtifactService) LastSave() *artifact.SaveRequest {
	f.mu.RLock()
	defer f.mu.RUnlock()
	if len(f.saves) == 0 {
		return nil
	}
	return f.saves[len(f.saves)-1]
}
