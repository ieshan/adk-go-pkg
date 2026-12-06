package file_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/ieshan/adk-go-pkg/artifact/file"
	"google.golang.org/adk/v2/artifact"
	"google.golang.org/genai"
)

// --- helpers ---

func newService(t *testing.T) *file.Service {
	t.Helper()
	svc, err := file.New(file.Config{RootDir: t.TempDir()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = svc.Close() })
	return svc
}

const (
	testApp     = "myapp"
	testUser    = "user1"
	testSession = "session1"
)

func saveText(t *testing.T, svc artifact.Service, fileName, text string) *artifact.SaveResponse {
	t.Helper()
	resp, err := svc.Save(context.Background(), &artifact.SaveRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
		FileName:  fileName,
		Part:      &genai.Part{Text: text},
	})
	if err != nil {
		t.Fatalf("Save(%q): %v", fileName, err)
	}
	return resp
}

// --- tests ---

// TestSave_NewArtifact verifies that saving a text artifact for the first time
// returns version 0 and writes a content file to disk.
func TestSave_NewArtifact(t *testing.T) {
	rootDir := t.TempDir()
	svc, err := file.New(file.Config{RootDir: rootDir})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = svc.Close() })

	resp, err := svc.Save(context.Background(), &artifact.SaveRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
		FileName:  "hello.txt",
		Part:      &genai.Part{Text: "hello world"},
	})
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if resp.Version != 0 {
		t.Errorf("Version: got %d, want 0", resp.Version)
	}

	// Verify the version directory exists on disk.
	versionDir := filepath.Join(rootDir, "users", testUser, "sessions", testSession,
		"artifacts", "hello.txt", "versions", fmt.Sprintf("%d", resp.Version))
	if _, err := os.Stat(versionDir); err != nil {
		t.Errorf("version dir not found: %v", err)
	}
	// Verify metadata.json was written.
	if _, err := os.Stat(filepath.Join(versionDir, "metadata.json")); err != nil {
		t.Errorf("metadata.json not found: %v", err)
	}
}

// TestSave_IncrementVersion verifies that saving an artifact twice yields
// versions 0 and 1.
func TestSave_IncrementVersion(t *testing.T) {
	svc := newService(t)

	r0 := saveText(t, svc, "notes.txt", "v0 content")
	if r0.Version != 0 {
		t.Errorf("first save: got version %d, want 0", r0.Version)
	}

	r1 := saveText(t, svc, "notes.txt", "v1 content")
	if r1.Version != 1 {
		t.Errorf("second save: got version %d, want 1", r1.Version)
	}
}

// TestSave_BinaryContent verifies that saving a Part with InlineData writes
// the raw bytes to the version directory on disk.
func TestSave_BinaryContent(t *testing.T) {
	rootDir := t.TempDir()
	svc, err := file.New(file.Config{RootDir: rootDir})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = svc.Close() })

	data := []byte{0x89, 0x50, 0x4e, 0x47} // PNG magic bytes
	resp, err := svc.Save(context.Background(), &artifact.SaveRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
		FileName:  "image.png",
		Part: &genai.Part{InlineData: &genai.Blob{
			Data:     data,
			MIMEType: "image/png",
		}},
	})
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if resp.Version != 0 {
		t.Errorf("Version: got %d, want 0", resp.Version)
	}

	versionDir := filepath.Join(rootDir, "users", testUser, "sessions", testSession,
		"artifacts", "image.png", "versions", fmt.Sprintf("%d", resp.Version))
	entries, err := os.ReadDir(versionDir)
	if err != nil {
		t.Fatalf("ReadDir version dir: %v", err)
	}

	var foundContent bool
	for _, e := range entries {
		if e.Name() == "metadata.json" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(versionDir, e.Name()))
		if err != nil {
			t.Fatalf("ReadFile content: %v", err)
		}
		if string(raw) != string(data) {
			t.Errorf("content mismatch: got %v, want %v", raw, data)
		}
		foundContent = true
	}
	if !foundContent {
		t.Error("no content file found in version directory")
	}
}

// TestLoad_LatestVersion saves 3 versions and verifies that loading without
// specifying a version (nil) returns the latest content.
func TestLoad_LatestVersion(t *testing.T) {
	svc := newService(t)

	saveText(t, svc, "doc.txt", "version A")
	saveText(t, svc, "doc.txt", "version B")
	saveText(t, svc, "doc.txt", "version C")

	resp, err := svc.Load(context.Background(), &artifact.LoadRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
		FileName:  "doc.txt",
		// nil Version means "latest"
	})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if resp.Part == nil {
		t.Fatal("Load returned nil Part")
	}
	if resp.Part.Text != "version C" {
		t.Errorf("got %q, want %q", resp.Part.Text, "version C")
	}
}

// TestLoad_SpecificVersion saves 3 versions and verifies that requesting
// version 1 returns the content from that exact version.
func TestLoad_SpecificVersion(t *testing.T) {
	svc := newService(t)

	saveText(t, svc, "doc.txt", "version 0 text")
	saveText(t, svc, "doc.txt", "version 1 text")
	saveText(t, svc, "doc.txt", "version 2 text")

	resp, err := svc.Load(context.Background(), &artifact.LoadRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
		FileName:  "doc.txt",
		Version:   new(int64(1)),
	})
	if err != nil {
		t.Fatalf("Load(version=1): %v", err)
	}
	if resp.Part.Text != "version 1 text" {
		t.Errorf("got %q, want %q", resp.Part.Text, "version 1 text")
	}
}

// TestLoad_NotFound verifies that loading a non-existent artifact returns an
// error wrapping fs.ErrNotExist.
func TestLoad_NotFound(t *testing.T) {
	svc := newService(t)

	_, err := svc.Load(context.Background(), &artifact.LoadRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
		FileName:  "nonexistent.txt",
	})
	if err == nil {
		t.Fatal("got nil error, want non-nil error")
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("got %v, want fs.ErrNotExist", err)
	}
}

// TestDelete_RemovesArtifact saves an artifact then deletes it, verifying the artifact
// directory is removed from disk.
func TestDelete_RemovesArtifact(t *testing.T) {
	rootDir := t.TempDir()
	svc, err := file.New(file.Config{RootDir: rootDir})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = svc.Close() })

	saveText(t, svc, "todel.txt", "to be deleted")

	if err := svc.Delete(context.Background(), &artifact.DeleteRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
		FileName:  "todel.txt",
	}); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	artifactDir := filepath.Join(rootDir, "users", testUser, "sessions", testSession,
		"artifacts", "todel.txt")
	if _, statErr := os.Stat(artifactDir); !os.IsNotExist(statErr) {
		t.Error("artifact dir still exists after Delete")
	}
}

// TestList_SessionScoped saves two artifacts in a session and verifies List
// returns both filenames sorted alphabetically.
func TestList_SessionScoped(t *testing.T) {
	svc := newService(t)

	saveText(t, svc, "bravo.txt", "b")
	saveText(t, svc, "alpha.txt", "a")

	resp, err := svc.List(context.Background(), &artifact.ListRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
	})
	if err != nil {
		t.Fatalf("List: %v", err)
	}

	want := []string{"alpha.txt", "bravo.txt"}
	got := make([]string, len(resp.FileNames))
	copy(got, resp.FileNames)
	sort.Strings(got)

	if len(got) != len(want) {
		t.Fatalf("FileNames: got %v, want %v", got, want)
	}
	for i, w := range want {
		if got[i] != w {
			t.Errorf("FileNames[%d]: got %q, want %q", i, got[i], w)
		}
	}
}

// TestList_UserScoped saves one user-scoped artifact (filename prefixed with
// "user:") and one session-scoped artifact, then verifies List returns both.
func TestList_UserScoped(t *testing.T) {
	svc := newService(t)

	saveText(t, svc, "session-only.txt", "session content")
	saveText(t, svc, "user:shared.txt", "user-scoped content")

	resp, err := svc.List(context.Background(), &artifact.ListRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
	})
	if err != nil {
		t.Fatalf("List: %v", err)
	}

	want := []string{"session-only.txt", "user:shared.txt"}
	got := make([]string, len(resp.FileNames))
	copy(got, resp.FileNames)
	sort.Strings(got)

	if len(got) != len(want) {
		t.Fatalf("FileNames: got %v, want %v", got, want)
	}
	for i, w := range want {
		if got[i] != w {
			t.Errorf("FileNames[%d]: got %q, want %q", i, got[i], w)
		}
	}
}

// TestVersions_AscendingOrder saves 3 versions and verifies Versions returns [0, 1, 2] in
// ascending sorted order.
func TestVersions_AscendingOrder(t *testing.T) {
	svc := newService(t)

	saveText(t, svc, "versioned.txt", "v0")
	saveText(t, svc, "versioned.txt", "v1")
	saveText(t, svc, "versioned.txt", "v2")

	resp, err := svc.Versions(context.Background(), &artifact.VersionsRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
		FileName:  "versioned.txt",
	})
	if err != nil {
		t.Fatalf("Versions: %v", err)
	}

	want := []int64{0, 1, 2}
	if len(resp.Versions) != len(want) {
		t.Fatalf("Versions: got %v, want %v", resp.Versions, want)
	}
	for i, w := range want {
		if resp.Versions[i] != w {
			t.Errorf("Versions[%d]: got %d, want %d", i, resp.Versions[i], w)
		}
	}
}

// TestSave_PathTraversal verifies that a filename containing ".." is rejected.
func TestSave_PathTraversal(t *testing.T) {
	svc := newService(t)

	_, err := svc.Save(context.Background(), &artifact.SaveRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
		FileName:  "../secret",
		Part:      &genai.Part{Text: "should not be written"},
	})
	if err == nil {
		t.Fatal("got nil error, want error for path traversal filename")
	}
}

// TestSave_AbsolutePath verifies that an absolute filename is rejected.
func TestSave_AbsolutePath(t *testing.T) {
	svc := newService(t)

	_, err := svc.Save(context.Background(), &artifact.SaveRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
		FileName:  "/etc/passwd",
		Part:      &genai.Part{Text: "should not be written"},
	})
	if err == nil {
		t.Fatal("got nil error, want error for absolute path filename")
	}
}

// TestPathSegmentValidation verifies that Save rejects UserID and SessionID
// values that are unsafe as path components: path traversal (".."), empty
// strings, absolute paths, and path separators. It also confirms that a valid
// single-segment ID succeeds. These checks are defence-in-depth on top of the
// kernel-level os.Root boundary and the ADK-Go Validate methods.
func TestPathSegmentValidation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		userID    string
		sessionID string
		wantErr   bool
	}{
		{
			name:      "traversal in user_id",
			userID:    "alice/../bob",
			sessionID: testSession,
			wantErr:   true,
		},
		{
			name:      "traversal in session_id",
			userID:    testUser,
			sessionID: "alice/../bob",
			wantErr:   true,
		},
		{
			name:      "empty user_id",
			userID:    "",
			sessionID: testSession,
			wantErr:   true,
		},
		{
			name:      "absolute path as user_id",
			userID:    "/etc",
			sessionID: testSession,
			wantErr:   true,
		},
		{
			name:      "forward slash separator in user_id",
			userID:    "foo/bar",
			sessionID: testSession,
			wantErr:   true,
		},
		{
			name:      "backslash separator in user_id",
			userID:    "foo\\bar",
			sessionID: testSession,
			wantErr:   true,
		},
		{
			name:      "valid user_id",
			userID:    "alice",
			sessionID: testSession,
			wantErr:   false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			svc := newService(t)

			_, err := svc.Save(context.Background(), &artifact.SaveRequest{
				AppName:   testApp,
				UserID:    tc.userID,
				SessionID: tc.sessionID,
				FileName:  "test.txt",
				Part:      &genai.Part{Text: "hello"},
			})
			if tc.wantErr {
				if err == nil {
					t.Fatalf("Save: got nil error, want error for user_id=%q session_id=%q",
						tc.userID, tc.sessionID)
				}
			} else {
				if err != nil {
					t.Fatalf("Save: got unexpected error for user_id=%q session_id=%q: %v",
						tc.userID, tc.sessionID, err)
				}
			}
		})
	}

	// Also verify Load rejects the same malicious path segments.
	for _, tc := range tests {
		t.Run("Load/"+tc.name, func(t *testing.T) {
			t.Parallel()

			svc := newService(t)

			_, err := svc.Load(context.Background(), &artifact.LoadRequest{
				AppName:   testApp,
				UserID:    tc.userID,
				SessionID: tc.sessionID,
				FileName:  "test.txt",
			})
			if tc.wantErr {
				if err == nil {
					t.Fatalf("Load: got nil error, want error for user_id=%q session_id=%q",
						tc.userID, tc.sessionID)
				}
			} else {
				// For valid IDs, Load on a non-existent artifact returns
				// fs.ErrNotExist, which is not a validation error.
				if err == nil {
					return
				}
				if !errors.Is(err, fs.ErrNotExist) {
					t.Fatalf("Load: got unexpected error for user_id=%q session_id=%q: %v",
						tc.userID, tc.sessionID, err)
				}
			}
		})
	}
}

// TestGetArtifactVersion_Latest verifies that GetArtifactVersion returns
// metadata for the latest version when Version is nil.
func TestGetArtifactVersion_Latest(t *testing.T) {
	svc := newService(t)
	ctx := context.Background()

	// Save two versions
	_, err := svc.Save(ctx, &artifact.SaveRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
		FileName:  "test.txt",
		Part:      &genai.Part{Text: "version 0"},
	})
	if err != nil {
		t.Fatal(err)
	}

	_, err = svc.Save(ctx, &artifact.SaveRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
		FileName:  "test.txt",
		Part:      &genai.Part{Text: "version 1"},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Get latest version (nil Version)
	resp, err := svc.GetArtifactVersion(ctx, &artifact.GetArtifactVersionRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
		FileName:  "test.txt",
	})
	if err != nil {
		t.Fatal(err)
	}

	if resp.ArtifactVersion == nil {
		t.Fatal("got nil, want non-nil ArtifactVersion")
	}
	if resp.ArtifactVersion.Version != 1 {
		t.Errorf("got %d, want version 1 (latest)", resp.ArtifactVersion.Version)
	}
	if resp.ArtifactVersion.MimeType != "text/plain" {
		t.Errorf("got %q, want MIME type text/plain", resp.ArtifactVersion.MimeType)
	}
	if resp.ArtifactVersion.CanonicalURI == "" {
		t.Error("got empty CanonicalURI, want non-empty")
	}
}

// TestGetArtifactVersion_SpecificVersion verifies that GetArtifactVersion
// returns metadata for a specific version.
func TestGetArtifactVersion_SpecificVersion(t *testing.T) {
	svc := newService(t)
	ctx := context.Background()

	// Save two versions so explicit version zero is distinguishable from latest.
	saveText(t, svc, "test.txt", "version 0")
	saveText(t, svc, "test.txt", "version 1")

	// Get specific version 0.
	resp, err := svc.GetArtifactVersion(ctx, &artifact.GetArtifactVersionRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
		FileName:  "test.txt",
		Version:   new(int64(0)),
	})
	if err != nil {
		t.Fatal(err)
	}

	if resp.ArtifactVersion.Version != 0 {
		t.Errorf("got %d, want version 0", resp.ArtifactVersion.Version)
	}
}

// TestGetArtifactVersion_NotFound verifies that GetArtifactVersion returns
// an error when the artifact does not exist.
func TestGetArtifactVersion_NotFound(t *testing.T) {
	svc := newService(t)
	ctx := context.Background()

	_, err := svc.GetArtifactVersion(ctx, &artifact.GetArtifactVersionRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
		FileName:  "nonexistent.txt",
	})
	if err == nil {
		t.Fatal("got nil error, want error for non-existent artifact")
	}
}

// TestGetArtifactVersion_InvalidFileName verifies that GetArtifactVersion
// validates the filename and rejects path traversal attempts.
func TestGetArtifactVersion_InvalidFileName(t *testing.T) {
	svc := newService(t)
	ctx := context.Background()

	_, err := svc.GetArtifactVersion(ctx, &artifact.GetArtifactVersionRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
		FileName:  "../secret.txt",
	})
	if err == nil {
		t.Fatal("got nil error, want error for path traversal filename")
	}
}

// TestLoad_ExplicitZeroVersion verifies that explicit version zero loads the
// first version instead of acting as a latest-version sentinel.
func TestLoad_ExplicitZeroVersion(t *testing.T) {
	svc := newService(t)

	saveText(t, svc, "doc.txt", "version 0 text")
	saveText(t, svc, "doc.txt", "version 1 text")

	resp, err := svc.Load(context.Background(), &artifact.LoadRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
		FileName:  "doc.txt",
		Version:   new(int64(0)),
	})
	if err != nil {
		t.Fatalf("Load(version=0): %v", err)
	}
	if resp.Part.Text != "version 0 text" {
		t.Errorf("Load(version=0) text = %q, want %q", resp.Part.Text, "version 0 text")
	}
}

// TestLoad_VersionNotFound verifies that negative and missing positive
// versions return fs.ErrNotExist.
func TestLoad_VersionNotFound(t *testing.T) {
	svc := newService(t)
	saveText(t, svc, "doc.txt", "version 0 text")
	saveText(t, svc, "doc.txt", "version 1 text")

	for _, version := range []int64{-1, 2, 99} {
		t.Run(fmt.Sprintf("version %d", version), func(t *testing.T) {
			_, err := svc.Load(context.Background(), &artifact.LoadRequest{
				AppName:   testApp,
				UserID:    testUser,
				SessionID: testSession,
				FileName:  "doc.txt",
				Version:   new(version),
			})
			if !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("Load(version=%d) error = %v, want fs.ErrNotExist", version, err)
			}
		})
	}
}

// TestDelete_SpecificVersion verifies that deleting one version removes only
// that version and latest resolution falls back to the highest remaining
// version.
func TestDelete_SpecificVersion(t *testing.T) {
	svc := newService(t)

	saveText(t, svc, "doc.txt", "version 0")
	saveText(t, svc, "doc.txt", "version 1")
	saveText(t, svc, "doc.txt", "version 2")

	if err := svc.Delete(context.Background(), &artifact.DeleteRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
		FileName:  "doc.txt",
		Version:   new(int64(2)),
	}); err != nil {
		t.Fatalf("Delete(version=2): %v", err)
	}

	latest, err := svc.Load(context.Background(), &artifact.LoadRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
		FileName:  "doc.txt",
	})
	if err != nil {
		t.Fatalf("Load(latest): %v", err)
	}
	if latest.Part.Text != "version 1" {
		t.Errorf("Load(latest) text = %q, want %q", latest.Part.Text, "version 1")
	}
	_, err = svc.Load(context.Background(), &artifact.LoadRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
		FileName:  "doc.txt",
		Version:   new(int64(2)),
	})
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Load(deleted version=2) error = %v, want fs.ErrNotExist", err)
	}
}

// TestDelete_VersionZero verifies that explicit version zero deletes only the
// first version, not the whole artifact.
func TestDelete_VersionZero(t *testing.T) {
	svc := newService(t)

	saveText(t, svc, "doc.txt", "version 0")
	saveText(t, svc, "doc.txt", "version 1")

	if err := svc.Delete(context.Background(), &artifact.DeleteRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
		FileName:  "doc.txt",
		Version:   new(int64(0)),
	}); err != nil {
		t.Fatalf("Delete(version=0): %v", err)
	}
	_, err := svc.Load(context.Background(), &artifact.LoadRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
		FileName:  "doc.txt",
		Version:   new(int64(0)),
	})
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Load(deleted version=0) error = %v, want fs.ErrNotExist", err)
	}
	latest, err := svc.Load(context.Background(), &artifact.LoadRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
		FileName:  "doc.txt",
	})
	if err != nil {
		t.Fatalf("Load(latest): %v", err)
	}
	if latest.Part.Text != "version 1" {
		t.Errorf("Load(latest) text = %q, want %q", latest.Part.Text, "version 1")
	}
}

// TestSave_AfterVersionDelete verifies versions are never renumbered: after a
// gap is created, Save allocates max(existing)+1 rather than filling the gap.
func TestSave_AfterVersionDelete(t *testing.T) {
	svc := newService(t)

	saveText(t, svc, "doc.txt", "version 0")
	saveText(t, svc, "doc.txt", "version 1")
	saveText(t, svc, "doc.txt", "version 2")
	if err := svc.Delete(context.Background(), &artifact.DeleteRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
		FileName:  "doc.txt",
		Version:   new(int64(1)),
	}); err != nil {
		t.Fatalf("Delete(version=1): %v", err)
	}

	resp := saveText(t, svc, "doc.txt", "version 3")
	if resp.Version != 3 {
		t.Errorf("Save() version = %d, want 3", resp.Version)
	}
	versions, err := svc.Versions(context.Background(), &artifact.VersionsRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
		FileName:  "doc.txt",
	})
	if err != nil {
		t.Fatalf("Versions(): %v", err)
	}
	want := []int64{0, 2, 3}
	if len(versions.Versions) != len(want) {
		t.Fatalf("Versions() = %v, want %v", versions.Versions, want)
	}
	for i := range want {
		if versions.Versions[i] != want[i] {
			t.Errorf("Versions()[%d] = %d, want %d", i, versions.Versions[i], want[i])
		}
	}
}

// TestDelete_FinalVersionRemovesArtifactFromList verifies deleting the last
// remaining version removes the artifact from List and makes latest loads fail.
func TestDelete_FinalVersionRemovesArtifactFromList(t *testing.T) {
	svc := newService(t)
	saveText(t, svc, "doc.txt", "version 0")

	if err := svc.Delete(context.Background(), &artifact.DeleteRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
		FileName:  "doc.txt",
		Version:   new(int64(0)),
	}); err != nil {
		t.Fatalf("Delete(version=0): %v", err)
	}
	list, err := svc.List(context.Background(), &artifact.ListRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
	})
	if err != nil {
		t.Fatalf("List(): %v", err)
	}
	for _, name := range list.FileNames {
		if name == "doc.txt" {
			t.Errorf("List() contains %q after deleting final version", name)
		}
	}
	_, err = svc.Load(context.Background(), &artifact.LoadRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
		FileName:  "doc.txt",
	})
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Load(latest) error = %v, want fs.ErrNotExist", err)
	}
}

// TestDelete_SpecificVersionUserScoped verifies per-version deletion for
// artifacts in the user-scoped namespace.
func TestDelete_SpecificVersionUserScoped(t *testing.T) {
	svc := newService(t)
	saveText(t, svc, "user:shared.txt", "version 0")
	saveText(t, svc, "user:shared.txt", "version 1")

	if err := svc.Delete(context.Background(), &artifact.DeleteRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
		FileName:  "user:shared.txt",
		Version:   new(int64(1)),
	}); err != nil {
		t.Fatalf("Delete(user-scoped version=1): %v", err)
	}
	latest, err := svc.Load(context.Background(), &artifact.LoadRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
		FileName:  "user:shared.txt",
	})
	if err != nil {
		t.Fatalf("Load(user-scoped latest): %v", err)
	}
	if latest.Part.Text != "version 0" {
		t.Errorf("Load(user-scoped latest) text = %q, want %q", latest.Part.Text, "version 0")
	}
}

// TestDelete_MissingSpecificVersion verifies that deleting a missing version
// is an idempotent no-op.
func TestDelete_MissingSpecificVersion(t *testing.T) {
	svc := newService(t)
	saveText(t, svc, "doc.txt", "version 0")

	if err := svc.Delete(context.Background(), &artifact.DeleteRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
		FileName:  "doc.txt",
		Version:   new(int64(99)),
	}); err != nil {
		t.Errorf("Delete(missing version=99) error = %v, want nil", err)
	}
}

// TestGetArtifactVersion_VersionNotFound verifies negative and missing
// positive versions return fs.ErrNotExist.
func TestGetArtifactVersion_VersionNotFound(t *testing.T) {
	svc := newService(t)
	saveText(t, svc, "doc.txt", "version 0")

	for _, version := range []int64{-1, 1, 99} {
		t.Run(fmt.Sprintf("version %d", version), func(t *testing.T) {
			_, err := svc.GetArtifactVersion(context.Background(), &artifact.GetArtifactVersionRequest{
				AppName:   testApp,
				UserID:    testUser,
				SessionID: testSession,
				FileName:  "doc.txt",
				Version:   new(version),
			})
			if !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("GetArtifactVersion(version=%d) error = %v, want fs.ErrNotExist", version, err)
			}
		})
	}
}

// TestSave_CustomMetadata verifies caller metadata is persisted with each
// version and non-string values are converted to strings as required by the
// artifact.Service contract.
func TestSave_CustomMetadata(t *testing.T) {
	svc := newService(t)

	_, err := svc.Save(context.Background(), &artifact.SaveRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
		FileName:  "doc.txt",
		Part:      &genai.Part{Text: "content"},
		CustomMetadata: map[string]any{
			"owner":   "alice",
			"version": 42,
			"public":  true,
		},
	})
	if err != nil {
		t.Fatalf("Save(): %v", err)
	}
	got, err := svc.GetArtifactVersion(context.Background(), &artifact.GetArtifactVersionRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
		FileName:  "doc.txt",
		Version:   new(int64(0)),
	})
	if err != nil {
		t.Fatalf("GetArtifactVersion(version=0): %v", err)
	}
	want := map[string]any{"owner": "alice", "version": "42", "public": "true"}
	if diff := cmp.Diff(want, got.ArtifactVersion.CustomMetadata); diff != "" {
		t.Errorf("CustomMetadata diff (-want +got):\n%s", diff)
	}
}

// TestGetArtifactVersion_EmptyCustomMetadata verifies the returned metadata
// map is non-nil even when no custom metadata was saved.
func TestGetArtifactVersion_EmptyCustomMetadata(t *testing.T) {
	svc := newService(t)
	saveText(t, svc, "doc.txt", "content")
	got, err := svc.GetArtifactVersion(context.Background(), &artifact.GetArtifactVersionRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
		FileName:  "doc.txt",
	})
	if err != nil {
		t.Fatalf("GetArtifactVersion(): %v", err)
	}
	if got.ArtifactVersion.CustomMetadata == nil {
		t.Error("CustomMetadata = nil, want non-nil empty map")
	}
	if len(got.ArtifactVersion.CustomMetadata) != 0 {
		t.Errorf("CustomMetadata = %v, want empty", got.ArtifactVersion.CustomMetadata)
	}
}

// TestService_Close verifies that Close releases the underlying os.Root and
// that operations after Close return an error. It also verifies that double
// Close is safe.
func TestService_Close(t *testing.T) {
	svc := newService(t)

	// Save should work before Close.
	saveText(t, svc, "before.txt", "before close")

	// Close the service manually. t.Cleanup will call Close again (idempotent).
	if err := svc.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}

	// Double close should not panic.
	if err := svc.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}

	// Save after Close should fail.
	_, err := svc.Save(context.Background(), &artifact.SaveRequest{
		AppName:   testApp,
		UserID:    testUser,
		SessionID: testSession,
		FileName:  "after.txt",
		Part:      &genai.Part{Text: "after close"},
	})
	if err == nil {
		t.Fatal("got nil error, want error after Close")
	}
}
