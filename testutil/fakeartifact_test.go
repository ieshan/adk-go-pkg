package testutil_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/ieshan/adk-go-pkg/testutil"
	"google.golang.org/adk/v2/artifact"
	"google.golang.org/genai"
)

func TestFakeArtifactService_SaveAndLoad(t *testing.T) {
	svc := testutil.NewFakeArtifactService()

	// Save
	resp, err := svc.Save(context.Background(), &artifact.SaveRequest{
		AppName:   "app",
		UserID:    "user",
		SessionID: "sess",
		FileName:  "test.txt",
		Part:      &genai.Part{Text: "hello"},
	})
	if err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	if resp.Version != 0 {
		t.Errorf("Save() version = %d, want 0", resp.Version)
	}

	// Load latest
	loadResp, err := svc.Load(context.Background(), &artifact.LoadRequest{
		AppName:   "app",
		UserID:    "user",
		SessionID: "sess",
		FileName:  "test.txt",
	})
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if loadResp.Part.Text != "hello" {
		t.Errorf("Load() text = %q, want %q", loadResp.Part.Text, "hello")
	}
}

func TestFakeArtifactService_Versioning(t *testing.T) {
	svc := testutil.NewFakeArtifactService()
	ctx := context.Background()

	// Save v0
	resp1, err := svc.Save(ctx, &artifact.SaveRequest{
		AppName: "app", UserID: "user", SessionID: "sess",
		FileName: "file.txt", Part: &genai.Part{Text: "v0"},
	})
	if err != nil {
		t.Fatalf("Save v0: %v", err)
	}
	if resp1.Version != 0 {
		t.Errorf("v0 = %d, want 0", resp1.Version)
	}

	// Save v1
	resp2, err := svc.Save(ctx, &artifact.SaveRequest{
		AppName: "app", UserID: "user", SessionID: "sess",
		FileName: "file.txt", Part: &genai.Part{Text: "v1"},
	})
	if err != nil {
		t.Fatalf("Save v1: %v", err)
	}
	if resp2.Version != 1 {
		t.Errorf("v1 = %d, want 1", resp2.Version)
	}

	// Load specific version
	loadResp, err := svc.Load(ctx, &artifact.LoadRequest{
		AppName: "app", UserID: "user", SessionID: "sess",
		FileName: "file.txt", Version: new(int64(0)),
	})
	if err != nil {
		t.Fatalf("Load(v0) error = %v", err)
	}
	if loadResp.Part.Text != "v0" {
		t.Errorf("Load(v0) text = %q, want %q", loadResp.Part.Text, "v0")
	}

	// Load latest (v1)
	loadResp2, err := svc.Load(ctx, &artifact.LoadRequest{
		AppName: "app", UserID: "user", SessionID: "sess",
		FileName: "file.txt",
	})
	if err != nil {
		t.Fatalf("Load latest: %v", err)
	}
	if loadResp2.Part.Text != "v1" {
		t.Errorf("Load(latest) text = %q, want %q", loadResp2.Part.Text, "v1")
	}

	// Versions
	verResp, err := svc.Versions(ctx, &artifact.VersionsRequest{
		AppName: "app", UserID: "user", SessionID: "sess",
		FileName: "file.txt",
	})
	if err != nil {
		t.Fatalf("Versions: %v", err)
	}
	if !slices.Equal(verResp.Versions, []int64{0, 1}) {
		t.Errorf("Versions() = %v, want [0 1]", verResp.Versions)
	}
}

func TestFakeArtifactService_List(t *testing.T) {
	svc := testutil.NewFakeArtifactService()
	ctx := context.Background()

	if _, err := svc.Save(ctx, &artifact.SaveRequest{
		AppName: "app", UserID: "user", SessionID: "sess",
		FileName: "a.txt", Part: &genai.Part{Text: "a"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Save(ctx, &artifact.SaveRequest{
		AppName: "app", UserID: "user", SessionID: "sess",
		FileName: "b.txt", Part: &genai.Part{Text: "b"},
	}); err != nil {
		t.Fatal(err)
	}

	listResp, err := svc.List(ctx, &artifact.ListRequest{
		AppName: "app", UserID: "user", SessionID: "sess",
	})
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(listResp.FileNames) != 2 {
		t.Errorf("List() count = %d, want 2", len(listResp.FileNames))
	}
	// Should be sorted.
	if listResp.FileNames[0] != "a.txt" || listResp.FileNames[1] != "b.txt" {
		t.Errorf("List() = %v, want [a.txt b.txt]", listResp.FileNames)
	}
}

func TestFakeArtifactService_Delete(t *testing.T) {
	svc := testutil.NewFakeArtifactService()
	ctx := context.Background()

	if _, err := svc.Save(ctx, &artifact.SaveRequest{
		AppName: "app", UserID: "user", SessionID: "sess",
		FileName: "del.txt", Part: &genai.Part{Text: "del"},
	}); err != nil {
		t.Fatal(err)
	}

	err := svc.Delete(ctx, &artifact.DeleteRequest{
		AppName: "app", UserID: "user", SessionID: "sess",
		FileName: "del.txt",
	})
	if err != nil {
		t.Fatalf("Delete() error = %v", err)
	}

	_, err = svc.Load(ctx, &artifact.LoadRequest{
		AppName: "app", UserID: "user", SessionID: "sess",
		FileName: "del.txt",
	})
	if err == nil {
		t.Error("Load() after Delete should fail")
	}
}

func TestFakeArtifactService_Preload(t *testing.T) {
	svc := testutil.NewFakeArtifactService()
	svc.PreloadArtifact("app", "user", "sess", "pre.txt", &genai.Part{Text: "preloaded"})

	loadResp, err := svc.Load(context.Background(), &artifact.LoadRequest{
		AppName: "app", UserID: "user", SessionID: "sess",
		FileName: "pre.txt",
	})
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if loadResp.Part.Text != "preloaded" {
		t.Errorf("Load() text = %q, want %q", loadResp.Part.Text, "preloaded")
	}
}

func TestFakeArtifactService_CallTracking(t *testing.T) {
	svc := testutil.NewFakeArtifactService()
	ctx := context.Background()

	if _, err := svc.Save(ctx, &artifact.SaveRequest{
		AppName: "app", UserID: "user", SessionID: "sess",
		FileName: "f.txt", Part: &genai.Part{Text: "x"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Load(ctx, &artifact.LoadRequest{
		AppName: "app", UserID: "user", SessionID: "sess",
		FileName: "f.txt",
	}); err != nil {
		t.Fatal(err)
	}

	if svc.SaveCount() != 1 {
		t.Errorf("SaveCount() = %d, want 1", svc.SaveCount())
	}
	if svc.LoadCount() != 1 {
		t.Errorf("LoadCount() = %d, want 1", svc.LoadCount())
	}
	lastSave := svc.LastSave()
	if lastSave == nil {
		t.Fatal("nil response")
	}
	if lastSave.FileName != "f.txt" {
		t.Errorf("LastSave().FileName = %q, want %q", lastSave.FileName, "f.txt")
	}
}

func TestFakeArtifactService_UserScoped(t *testing.T) {
	svc := testutil.NewFakeArtifactService()
	ctx := context.Background()

	// Save a user-scoped artifact (filename starts with "user:")
	resp, err := svc.Save(ctx, &artifact.SaveRequest{
		AppName: "app", UserID: "user", SessionID: "sess",
		FileName: "user:profile.txt", Part: &genai.Part{Text: "profile"},
	})
	if err != nil {
		t.Fatalf("Save() user-scoped error = %v", err)
	}
	if resp.Version != 0 {
		t.Errorf("Save() user-scoped version = %d, want 0", resp.Version)
	}

	// Load it back
	loadResp, err := svc.Load(ctx, &artifact.LoadRequest{
		AppName: "app", UserID: "user", SessionID: "sess",
		FileName: "user:profile.txt",
	})
	if err != nil {
		t.Fatalf("Load() user-scoped error = %v", err)
	}
	if loadResp.Part.Text != "profile" {
		t.Errorf("Load() user-scoped text = %q, want %q", loadResp.Part.Text, "profile")
	}
}

func TestPreloadUserScopedArtifact(t *testing.T) {
	t.Parallel()
	svc := testutil.NewFakeArtifactService()
	svc.PreloadArtifact("app", "alice", "sess1", "user:report.txt", &genai.Part{Text: "hello"})

	loadResp, err := svc.Load(context.Background(), &artifact.LoadRequest{
		AppName:   "app",
		UserID:    "alice",
		SessionID: "sess1",
		FileName:  "user:report.txt",
	})
	if err != nil {
		t.Fatalf("Load() user-scoped error = %v", err)
	}
	if loadResp.Part.Text != "hello" {
		t.Errorf("Load() user-scoped text = %q, want %q", loadResp.Part.Text, "hello")
	}
}

func TestFakeArtifactService_ExplicitZeroVersion(t *testing.T) {
	t.Parallel()
	svc := testutil.NewFakeArtifactService()
	ctx := context.Background()
	for _, text := range []string{"version 0", "version 1"} {
		if _, err := svc.Save(ctx, &artifact.SaveRequest{
			AppName: "app", UserID: "user", SessionID: "sess",
			FileName: "file.txt", Part: &genai.Part{Text: text},
		}); err != nil {
			t.Fatalf("Save(%q): %v", text, err)
		}
	}

	got, err := svc.Load(ctx, &artifact.LoadRequest{
		AppName: "app", UserID: "user", SessionID: "sess",
		FileName: "file.txt", Version: new(int64(0)),
	})
	if err != nil {
		t.Fatalf("Load(version=0) error = %v", err)
	}
	if got.Part.Text != "version 0" {
		t.Errorf("Load(version=0) text = %q, want %q", got.Part.Text, "version 0")
	}
}

func TestFakeArtifactService_VersionNotFound(t *testing.T) {
	t.Parallel()
	svc := testutil.NewFakeArtifactService()
	ctx := context.Background()
	if _, err := svc.Save(ctx, &artifact.SaveRequest{
		AppName: "app", UserID: "user", SessionID: "sess",
		FileName: "file.txt", Part: &genai.Part{Text: "version 0"},
	}); err != nil {
		t.Fatalf("Save(): %v", err)
	}

	for _, version := range []int64{-1, 1, 99} {
		t.Run(fmt.Sprintf("version %d", version), func(t *testing.T) {
			_, err := svc.Load(ctx, &artifact.LoadRequest{
				AppName: "app", UserID: "user", SessionID: "sess",
				FileName: "file.txt", Version: new(version),
			})
			if !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("Load(version=%d) error = %v, want fs.ErrNotExist", version, err)
			}
		})
	}
}

func TestFakeArtifactService_DeleteSpecificVersion(t *testing.T) {
	t.Parallel()
	svc := testutil.NewFakeArtifactService()
	ctx := context.Background()
	for _, text := range []string{"version 0", "version 1", "version 2"} {
		if _, err := svc.Save(ctx, &artifact.SaveRequest{
			AppName: "app", UserID: "user", SessionID: "sess",
			FileName: "file.txt", Part: &genai.Part{Text: text},
		}); err != nil {
			t.Fatalf("Save(%q): %v", text, err)
		}
	}

	if err := svc.Delete(ctx, &artifact.DeleteRequest{
		AppName: "app", UserID: "user", SessionID: "sess",
		FileName: "file.txt", Version: new(int64(2)),
	}); err != nil {
		t.Fatalf("Delete(version=2): %v", err)
	}
	latest, err := svc.Load(ctx, &artifact.LoadRequest{
		AppName: "app", UserID: "user", SessionID: "sess",
		FileName: "file.txt",
	})
	if err != nil {
		t.Fatalf("Load(latest): %v", err)
	}
	if latest.Part.Text != "version 1" {
		t.Errorf("Load(latest) text = %q, want %q", latest.Part.Text, "version 1")
	}
	_, err = svc.Load(ctx, &artifact.LoadRequest{
		AppName: "app", UserID: "user", SessionID: "sess",
		FileName: "file.txt", Version: new(int64(2)),
	})
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Load(deleted version=2) error = %v, want fs.ErrNotExist", err)
	}
}

func TestFakeArtifactService_VersionGapsNotRenumbered(t *testing.T) {
	t.Parallel()
	svc := testutil.NewFakeArtifactService()
	ctx := context.Background()
	for _, text := range []string{"version 0", "version 1", "version 2"} {
		if _, err := svc.Save(ctx, &artifact.SaveRequest{
			AppName: "app", UserID: "user", SessionID: "sess",
			FileName: "file.txt", Part: &genai.Part{Text: text},
		}); err != nil {
			t.Fatalf("Save(%q): %v", text, err)
		}
	}
	if err := svc.Delete(ctx, &artifact.DeleteRequest{
		AppName: "app", UserID: "user", SessionID: "sess",
		FileName: "file.txt", Version: new(int64(1)),
	}); err != nil {
		t.Fatalf("Delete(version=1): %v", err)
	}
	resp, err := svc.Save(ctx, &artifact.SaveRequest{
		AppName: "app", UserID: "user", SessionID: "sess",
		FileName: "file.txt", Part: &genai.Part{Text: "version 3"},
	})
	if err != nil {
		t.Fatalf("Save() after delete: %v", err)
	}
	if resp.Version != 3 {
		t.Errorf("Save() version = %d, want 3", resp.Version)
	}
	versions, err := svc.Versions(ctx, &artifact.VersionsRequest{
		AppName: "app", UserID: "user", SessionID: "sess",
		FileName: "file.txt",
	})
	if err != nil {
		t.Fatalf("Versions(): %v", err)
	}
	if !slices.Equal(versions.Versions, []int64{0, 2, 3}) {
		t.Errorf("Versions() = %v, want [0 2 3]", versions.Versions)
	}
}

func TestFakeArtifactService_DeleteVersionZero(t *testing.T) {
	t.Parallel()
	svc := testutil.NewFakeArtifactService()
	ctx := context.Background()
	for _, text := range []string{"version 0", "version 1"} {
		if _, err := svc.Save(ctx, &artifact.SaveRequest{
			AppName: "app", UserID: "user", SessionID: "sess",
			FileName: "file.txt", Part: &genai.Part{Text: text},
		}); err != nil {
			t.Fatalf("Save(%q): %v", text, err)
		}
	}
	if err := svc.Delete(ctx, &artifact.DeleteRequest{
		AppName: "app", UserID: "user", SessionID: "sess",
		FileName: "file.txt", Version: new(int64(0)),
	}); err != nil {
		t.Fatalf("Delete(version=0): %v", err)
	}
	versions, err := svc.Versions(ctx, &artifact.VersionsRequest{
		AppName: "app", UserID: "user", SessionID: "sess",
		FileName: "file.txt",
	})
	if err != nil {
		t.Fatalf("Versions(): %v", err)
	}
	if !slices.Equal(versions.Versions, []int64{1}) {
		t.Errorf("Versions() = %v, want [1]", versions.Versions)
	}
}

func TestFakeArtifactService_DeleteFinalVersion(t *testing.T) {
	t.Parallel()
	svc := testutil.NewFakeArtifactService()
	ctx := context.Background()
	if _, err := svc.Save(ctx, &artifact.SaveRequest{
		AppName: "app", UserID: "user", SessionID: "sess",
		FileName: "file.txt", Part: &genai.Part{Text: "version 0"},
	}); err != nil {
		t.Fatalf("Save(): %v", err)
	}
	if err := svc.Delete(ctx, &artifact.DeleteRequest{
		AppName: "app", UserID: "user", SessionID: "sess",
		FileName: "file.txt", Version: new(int64(0)),
	}); err != nil {
		t.Fatalf("Delete(version=0): %v", err)
	}
	list, err := svc.List(ctx, &artifact.ListRequest{AppName: "app", UserID: "user", SessionID: "sess"})
	if err != nil {
		t.Fatalf("List(): %v", err)
	}
	if slices.Contains(list.FileNames, "file.txt") {
		t.Errorf("List() = %v, want file.txt removed", list.FileNames)
	}
}

func TestFakeArtifactService_GetArtifactVersion(t *testing.T) {
	t.Parallel()
	svc := testutil.NewFakeArtifactService()
	ctx := context.Background()
	for _, text := range []string{"version 0", "version 1"} {
		if _, err := svc.Save(ctx, &artifact.SaveRequest{
			AppName: "app", UserID: "user", SessionID: "sess",
			FileName: "file.txt", Part: &genai.Part{Text: text},
		}); err != nil {
			t.Fatalf("Save(%q): %v", text, err)
		}
	}

	latest, err := svc.GetArtifactVersion(ctx, &artifact.GetArtifactVersionRequest{
		AppName: "app", UserID: "user", SessionID: "sess",
		FileName: "file.txt",
	})
	if err != nil {
		t.Fatalf("GetArtifactVersion(latest): %v", err)
	}
	if latest.ArtifactVersion.Version != 1 {
		t.Errorf("GetArtifactVersion(latest).Version = %d, want 1", latest.ArtifactVersion.Version)
	}
	first, err := svc.GetArtifactVersion(ctx, &artifact.GetArtifactVersionRequest{
		AppName: "app", UserID: "user", SessionID: "sess",
		FileName: "file.txt", Version: new(int64(0)),
	})
	if err != nil {
		t.Fatalf("GetArtifactVersion(version=0): %v", err)
	}
	if first.ArtifactVersion.Version != 0 {
		t.Errorf("GetArtifactVersion(version=0).Version = %d, want 0", first.ArtifactVersion.Version)
	}
}

func TestFakeArtifactService_CustomMetadata(t *testing.T) {
	t.Parallel()
	svc := testutil.NewFakeArtifactService()
	ctx := context.Background()
	if _, err := svc.Save(ctx, &artifact.SaveRequest{
		AppName: "app", UserID: "user", SessionID: "sess",
		FileName: "file.txt", Part: &genai.Part{Text: "version 0"},
		CustomMetadata: map[string]any{"owner": "alice", "version": 42, "public": true},
	}); err != nil {
		t.Fatalf("Save(): %v", err)
	}
	got, err := svc.GetArtifactVersion(ctx, &artifact.GetArtifactVersionRequest{
		AppName: "app", UserID: "user", SessionID: "sess",
		FileName: "file.txt", Version: new(int64(0)),
	})
	if err != nil {
		t.Fatalf("GetArtifactVersion(version=0): %v", err)
	}
	want := map[string]any{"owner": "alice", "version": "42", "public": "true"}
	if diff := cmp.Diff(want, got.ArtifactVersion.CustomMetadata); diff != "" {
		t.Errorf("CustomMetadata diff (-want +got):\n%s", diff)
	}
}

func TestFakeArtifactService_EmptyCustomMetadata(t *testing.T) {
	t.Parallel()
	svc := testutil.NewFakeArtifactService()
	ctx := context.Background()
	if _, err := svc.Save(ctx, &artifact.SaveRequest{
		AppName: "app", UserID: "user", SessionID: "sess",
		FileName: "file.txt", Part: &genai.Part{Text: "version 0"},
	}); err != nil {
		t.Fatalf("Save(): %v", err)
	}
	got, err := svc.GetArtifactVersion(ctx, &artifact.GetArtifactVersionRequest{
		AppName: "app", UserID: "user", SessionID: "sess",
		FileName: "file.txt",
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

func TestFakeArtifactService_NotFound(t *testing.T) {
	svc := testutil.NewFakeArtifactService()
	_, err := svc.Load(context.Background(), &artifact.LoadRequest{
		AppName: "app", UserID: "user", SessionID: "sess",
		FileName: "missing.txt",
	})
	if err == nil {
		t.Error("Load() missing file should return error")
	}
}
