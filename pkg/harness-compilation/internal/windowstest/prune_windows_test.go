package windowstest

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Adyen/agent-marketplace/internal/fsboundary"
	hcc "github.com/Adyen/agent-marketplace/pkg/harness-compilation"
)

const staleBytes = "independently authored inert stale payload"
const replacementBytes = "foreign inert stale replacement"

// spec: harness-compilation/windows-sdk-prunes-stale-output
func TestWindowsSDKPrunesStaleOutput(t *testing.T) {
	result := compileFixture(t)
	root := t.TempDir()
	if _, err := hcc.Materialize(result, root); err != nil {
		t.Fatalf("write skill: %v", err)
	}
	stale := filepath.Join(root, "nested", "stale.txt")
	if err := os.Mkdir(filepath.Dir(stale), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, stale, staleBytes)
	report, err := hcc.Materialize(result, root, hcc.WithWriteMode(hcc.WriteModeSync), hcc.WithPruneStale(true))
	if err != nil {
		t.Fatalf("prune stale output: %+v %v", report, err)
	}
	assertFixture(t, filepath.Join(root, filepath.FromSlash(skillPath)), skillDoc)
	if _, err := os.Lstat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale payload remained: %v", err)
	}
	if _, err := os.Lstat(filepath.Dir(stale)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("empty stale parent remained: %v", err)
	}
	assertNoStage(t, root)
	assertNoQuarantine(t, root)
}

// spec: harness-compilation/windows-sdk-prune-preserves-a-replaced-stale-payload
func TestWindowsSDKPrunePreservesReplacedStalePayload(t *testing.T) {
	result := compileFixture(t)
	root := t.TempDir()
	if _, err := hcc.Materialize(result, root); err != nil {
		t.Fatalf("write skill: %v", err)
	}
	stale := filepath.Join(root, "stale.txt")
	writeFixture(t, stale, staleBytes)
	retained := filepath.Join(t.TempDir(), "original-stale")
	previous := slog.Default()
	t.Cleanup(func() { slog.SetDefault(previous) })
	replaced := false
	slog.SetDefault(slog.New(pruneObserver{
		Handler: slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelDebug}),
		onPhase: func(phase, _ string) {
			if replaced || phase != "sdk-stale-quarantine" {
				return
			}
			replaced = true
			if err := os.Rename(stale, retained); err != nil {
				t.Fatal(err)
			}
			writeFixture(t, stale, replacementBytes)
		},
	}))
	report, err := hcc.Materialize(result, root, hcc.WithWriteMode(hcc.WriteModeSync), hcc.WithPruneStale(true))
	if !replaced || !errors.Is(err, hcc.ErrStalePruneConflict) {
		t.Fatalf("replaced=%v; prune error = %v, report=%+v; want stale-prune conflict", replaced, err, report)
	}
	assertFixture(t, stale, replacementBytes)
	assertFixture(t, retained, staleBytes)
	assertFixture(t, filepath.Join(root, filepath.FromSlash(skillPath)), skillDoc)
	assertNoStage(t, root)
	assertNoQuarantine(t, root)
}

// spec: harness-compilation/windows-sdk-prune-refuses-multiply-linked-payloads
func TestWindowsSDKPruneRefusesHardLinkedPayload(t *testing.T) {
	result := compileFixture(t)
	root := t.TempDir()
	if _, err := hcc.Materialize(result, root); err != nil {
		t.Fatalf("write skill: %v", err)
	}
	stale := filepath.Join(root, "stale.txt")
	foreign := filepath.Join(t.TempDir(), "foreign.txt")
	writeFixture(t, stale, staleBytes)
	if err := os.Link(stale, foreign); err != nil {
		t.Fatal(err)
	}
	report, err := hcc.Materialize(result, root, hcc.WithWriteMode(hcc.WriteModeSync), hcc.WithPruneStale(true))
	if !errors.Is(err, fsboundary.ErrUnsafeFile) {
		t.Fatalf("hard-linked prune error = %v, report=%+v; want unsafe file", err, report)
	}
	assertFixture(t, stale, staleBytes)
	assertFixture(t, foreign, staleBytes)
	assertFixture(t, filepath.Join(root, filepath.FromSlash(skillPath)), skillDoc)
	assertNoStage(t, root)
	assertNoQuarantine(t, root)
	if err := os.Remove(foreign); err != nil {
		t.Fatal(err)
	}
	report, err = hcc.Materialize(result, root, hcc.WithWriteMode(hcc.WriteModeSync), hcc.WithPruneStale(true))
	if err != nil {
		t.Fatalf("healthy prune after unlinking foreign name: %+v %v", report, err)
	}
	if _, err := os.Lstat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("healthy prune left stale payload: %v", err)
	}
	assertFixture(t, filepath.Join(root, filepath.FromSlash(skillPath)), skillDoc)
}

// spec: harness-compilation/windows-sdk-prune-preserves-a-replaced-empty-parent-directory
func TestWindowsSDKPrunePreservesReplacedEmptyParent(t *testing.T) {
	result := compileFixture(t)
	root := t.TempDir()
	if _, err := hcc.Materialize(result, root); err != nil {
		t.Fatalf("write skill: %v", err)
	}
	parent := filepath.Join(root, "nested")
	if err := os.Mkdir(parent, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, filepath.Join(parent, "stale.txt"), staleBytes)
	retained := filepath.Join(t.TempDir(), "original-parent")
	foreign := filepath.Join(t.TempDir(), "foreign-parent")
	if err := os.Mkdir(foreign, 0o700); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, filepath.Join(foreign, "foreign.txt"), "foreign inert directory member")
	previous := slog.Default()
	t.Cleanup(func() { slog.SetDefault(previous) })
	replaced := false
	slog.SetDefault(slog.New(pruneObserver{
		Handler: slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelDebug}),
		onPhase: func(phase, path string) {
			if replaced || phase != "sdk-stale-empty-parent" || path != parent {
				return
			}
			replaced = true
			if err := os.Rename(parent, retained); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(foreign, parent); err != nil {
				t.Fatal(err)
			}
		},
	}))
	report, err := hcc.Materialize(result, root, hcc.WithWriteMode(hcc.WriteModeSync), hcc.WithPruneStale(true))
	if !replaced || !errors.Is(err, fsboundary.ErrGenerationConflict) {
		t.Fatalf("replaced=%v; cleanup error = %v, report=%+v; want generation conflict", replaced, err, report)
	}
	assertFixture(t, filepath.Join(parent, "foreign.txt"), "foreign inert directory member")
	if entries, err := os.ReadDir(retained); err != nil || len(entries) != 0 {
		t.Fatalf("original empty parent changed: %v %v", entries, err)
	}
	assertFixture(t, filepath.Join(root, filepath.FromSlash(skillPath)), skillDoc)
	assertNoStage(t, root)
	assertNoQuarantine(t, root)
}

type pruneObserver struct {
	slog.Handler
	onPhase func(phase, path string)
}

func (o pruneObserver) Handle(ctx context.Context, r slog.Record) error {
	phase, path := "", ""
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == "phase" {
			phase = a.Value.String()
		}
		if a.Key == "path" {
			path = a.Value.String()
		}
		return true
	})
	o.onPhase(phase, path)
	return o.Handler.Handle(ctx, r)
}

func assertNoQuarantine(t *testing.T, root string) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if strings.HasPrefix(entry.Name(), ".agent-marketplace-stale-") {
			t.Errorf("unexpected quarantine entry: %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
