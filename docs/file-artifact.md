# File Artifact Service

Package `artifact/file` provides a filesystem-backed implementation of the
ADK-Go `artifact.Service` interface.

## Overview

Artifacts are stored as versioned files on disk with JSON metadata sidecars.
Each `Save` call creates a new version; `Load` retrieves any version (or the
latest by default). The service supports both session-scoped and user-scoped
artifacts.

All filesystem access is scoped beneath an `*os.Root` opened from
`Config.RootDir` in the constructor, providing kernel-level path traversal
protection. Additionally, `UserID` and `SessionID` are validated as single
path components — empty strings, absolute paths, `..` traversal, and path
separators (`/`, `\`) are rejected. This prevents logical cross-user/session
access within the root (e.g. `UserID: "alice/../bob"`). Callers must call
`Close` to release the underlying file descriptor when the service is no
longer needed.

### Storage Layout

Session-scoped artifacts:

```
{RootDir}/users/{userID}/sessions/{sessionID}/artifacts/{fileName}/versions/{version}/
  +-- {filename}.txt       # text payload (or {filename} for binary, preserving original name)
  +-- metadata.json        # version metadata
```

User-scoped artifacts (filenames prefixed with `user:`):

```
{RootDir}/users/{userID}/artifacts/{fileName}/versions/{version}/
  +-- {filename}.txt       # text payload (or {filename} for binary)
  +-- metadata.json
```

Version numbering starts at 0. Each `Save` assigns the next version as
`max(existing) + 1`; versions are never renumbered or reused after deletion.
A nil `Version` in `Load` or `GetArtifactVersion` means "latest", while a
non-nil version selects that exact version (including explicit version 0).
`Delete` removes all versions when `Version` is nil and only the selected
version when it is non-nil.

> **Note:** `AppName` is not part of the on-disk path. It is only used when
> constructing the `CanonicalURI` returned in version metadata. Two saves
> with different `AppName` values but identical `UserID`, `SessionID`, and
> `FileName` write to the same on-disk location.

## API Reference

### Config

```go
type Config struct {
    // Base directory for all artifact data. Created if it does not exist.
    RootDir string
}
```

### New

```go
func New(cfg Config) (*Service, error)
```

Creates a `*Service` (which implements `artifact.Service`) backed by the local
filesystem. The root directory is created (with mode `0750`) if it does not
already exist, and an `*os.Root` is opened from it. Returns an error when
`RootDir` is empty or cannot be created/opened.

### Close

```go
func (s *Service) Close() error
```

Releases the underlying `*os.Root` file descriptor. Safe to call multiple
times. Callers should call this when the service is no longer needed,
typically via `defer svc.Close()`.

### VersionMetadata

Each version directory contains a `metadata.json` with:

```go
type VersionMetadata struct {
    Version        int64          `json:"version"`
    FileName       string         `json:"fileName"`
    MimeType       string         `json:"mimeType,omitempty"`
    CreateTime     time.Time      `json:"createTime"`
    CanonicalURI   string         `json:"canonicalUri"`
    CustomMetadata map[string]any `json:"customMetadata,omitempty"`
}
```

## Examples

### Save an Artifact

```go
svc, err := file.New(file.Config{RootDir: "/tmp/artifacts"})
if err != nil {
    log.Fatal(err)
}
defer svc.Close()

resp, err := svc.Save(ctx, &artifact.SaveRequest{
    AppName:   "myapp",
    UserID:    "alice",
    SessionID: "session-1",
    FileName:  "report.txt",
    Part:      &genai.Part{Text: "quarterly report content"},
})
if err != nil {
    log.Fatal(err)
}
fmt.Println("saved version:", resp.Version) // 0
```

> **Note:** `Save` ignores the caller-supplied `Version` field in the
> `SaveRequest`. The service auto-increments the version number as
> `max(existing) + 1`, starting at 0 for the first save. The `Version`
> returned in the response reflects the actual assigned version.

> **Note:** `CustomMetadata` values are converted to strings before being
> stored, as required by the `artifact.Service` contract. For example,
> `map[string]any{"version": 42}` is returned as `{"version": "42"}` from
> `GetArtifactVersion`. The returned metadata map is non-nil even when no
> custom metadata was saved.

### Save a Binary Artifact

```go
// Caller reads its own input from a host path before calling Save.
imageData, err := os.ReadFile("photo.png")
if err != nil {
    log.Fatal(err)
}

resp, err := svc.Save(ctx, &artifact.SaveRequest{
    AppName:   "myapp",
    UserID:    "alice",
    SessionID: "session-1",
    FileName:  "photo.png",
    Part: &genai.Part{
        InlineData: &genai.Blob{
            Data:     imageData,
            MIMEType: "image/png",
        },
    },
})
```

### Load an Artifact

> **Note:** A nil `Version` in `Load` resolves to "latest". An explicit
> non-nil zero selects the first version. `Delete` removes all versions only
> when its `Version` is nil; a non-nil version deletes just that version.

```go
// Load latest version (omit Version, or leave it nil)
loadResp, err := svc.Load(ctx, &artifact.LoadRequest{
    AppName:   "myapp",
    UserID:    "alice",
    SessionID: "session-1",
    FileName:  "report.txt",
})
if err != nil {
    log.Fatal(err)
}
fmt.Println(loadResp.Part.Text)

// Load a specific version
loadResp, err = svc.Load(ctx, &artifact.LoadRequest{
    AppName:   "myapp",
    UserID:    "alice",
    SessionID: "session-1",
    FileName:  "report.txt",
    Version:   new(int64(2)),
})
```

### List Artifacts

```go
listResp, err := svc.List(ctx, &artifact.ListRequest{
    AppName:   "myapp",
    UserID:    "alice",
    SessionID: "session-1",
})
if err != nil {
    log.Fatal(err)
}

for _, name := range listResp.FileNames {
    fmt.Println(name)
}
```

This returns both session-scoped and user-scoped artifact names, sorted
alphabetically.

### List Versions

```go
versResp, err := svc.Versions(ctx, &artifact.VersionsRequest{
    AppName:   "myapp",
    UserID:    "alice",
    SessionID: "session-1",
    FileName:  "report.txt",
})
if err != nil {
    log.Fatal(err)
}

for _, v := range versResp.Versions {
    fmt.Println("version:", v)
}
```

### Get Artifact Version Metadata

Retrieve metadata for a specific artifact version without loading the full content:

```go
// Get latest version metadata (omit Version, or leave it nil)
versionResp, err := svc.GetArtifactVersion(ctx, &artifact.GetArtifactVersionRequest{
    AppName:   "myapp",
    UserID:    "alice",
    SessionID: "session-1",
    FileName:  "report.txt",
})
if err != nil {
    log.Fatal(err)
}

fmt.Println("version:", versionResp.ArtifactVersion.Version)
fmt.Println("created at:", versionResp.ArtifactVersion.CreateTime)
fmt.Println("MIME type:", versionResp.ArtifactVersion.MimeType)
fmt.Println("canonical URI:", versionResp.ArtifactVersion.CanonicalURI)

// Get specific version metadata
versionResp, err = svc.GetArtifactVersion(ctx, &artifact.GetArtifactVersionRequest{
    AppName:   "myapp",
    UserID:    "alice",
    SessionID: "session-1",
    FileName:  "report.txt",
    Version:   new(int64(2)),
})
```

### Delete Artifact Versions

```go
// Delete only version 0. Other versions remain and are not renumbered.
err = svc.Delete(ctx, &artifact.DeleteRequest{
    AppName:   "myapp",
    UserID:    "alice",
    SessionID: "session-1",
    FileName:  "report.txt",
    Version:   new(int64(0)),
})

// Delete all versions. Omit Version, or leave it nil.
err = svc.Delete(ctx, &artifact.DeleteRequest{
    AppName:   "myapp",
    UserID:    "alice",
    SessionID: "session-1",
    FileName:  "report.txt",
})
```

The `ArtifactVersion` contains:
- `Version`: The version number
- `CreateTime`: Timestamp (RFC3339 time.Time)
- `MimeType`: The MIME type of the stored content
- `CanonicalURI`: A deterministic URI identifier for the artifact
- `CustomMetadata`: Optional user-defined metadata map

### User-Scoped Artifacts

Prefix the filename with `user:` to store artifacts outside any session:

```go
resp, err := svc.Save(ctx, &artifact.SaveRequest{
    AppName:   "myapp",
    UserID:    "alice",
    SessionID: "session-1",
    FileName:  "user:preferences",
    Part:      &genai.Part{Text: `{"theme":"dark"}`},
})
```

User-scoped artifacts are accessible from any session for the same user.

> **Portability note:** The `user:` prefix mapping uses the literal string
> `"user"` as a session-independent scoping marker. This prefix is
> case-sensitive and matched as a plain string prefix. On Windows, the `:`
> character in filenames is reserved for drive letters and alternate data
> streams; the `user:` prefix may not work correctly on Windows filesystems.
> It is primarily tested on Unix-like systems.
