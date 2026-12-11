package exttools

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type fakeFileInfo struct {
	name  string
	isDir bool
}

func (f fakeFileInfo) Name() string       { return f.name }
func (f fakeFileInfo) Size() int64        { return 1024 }
func (f fakeFileInfo) Mode() fs.FileMode  { return 0o755 }
func (f fakeFileInfo) ModTime() time.Time { return time.Time{} }
func (f fakeFileInfo) IsDir() bool        { return f.isDir }
func (f fakeFileInfo) Sys() any           { return nil }

func TestCatalogValidationAndLookup(t *testing.T) {
	if len(Catalog) == 0 {
		t.Fatal("Catalog is empty")
	}

	requiredIDs := []string{
		"vscode",
		"cursor",
		"beyond-compare",
		"kaleidoscope",
		"kdiff3",
		"p4merge",
		"meld",
		"winmerge",
		"sublime-merge",
		"araxis-merge",
		CustomID,
	}

	seen := map[string]bool{}
	for _, p := range Catalog {
		if err := p.Validate(); err != nil {
			t.Errorf("preset %q failed validation: %v", p.ID, err)
		}
		if seen[p.ID] {
			t.Errorf("duplicate preset id %q", p.ID)
		}
		seen[p.ID] = true
	}

	for _, id := range requiredIDs {
		p, ok := PresetByID(id)
		if !ok {
			t.Errorf("missing required preset %q", id)
			continue
		}
		if p.ID != id {
			t.Errorf("PresetByID(%q).ID = %q", id, p.ID)
		}
	}
	if _, ok := PresetByID("nonexistent"); ok {
		t.Error("PresetByID unexpectedly found nonexistent preset")
	}
	if len(DiffPresets()) == 0 || len(MergePresets()) == 0 {
		t.Error("DiffPresets and MergePresets must be non-empty")
	}

	invalidPresets := []Preset{
		{Name: "No ID", SupportsDiff: true, DiffArgs: []string{"$LOCAL", "$REMOTE"}},
		{ID: "no-name", SupportsDiff: true, DiffArgs: []string{"$LOCAL", "$REMOTE"}},
		{ID: "no-caps", Name: "No Caps"},
		{ID: "no-diff-args", Name: "No Diff Args", SupportsDiff: true},
		{ID: "no-merge-args", Name: "No Merge Args", SupportsMerge: true},
	}
	for _, p := range invalidPresets {
		if err := p.Validate(); err == nil {
			t.Errorf("expected validation error for preset %+v", p)
		}
	}
}

func TestDetectCrossPlatform(t *testing.T) {
	// macOS detection: PATH hit + /Applications + $HOME/Applications, ignoring directory entry.
	darwinDetector := Detector{
		GOOS: "darwin",
		LookPath: func(name string) (string, error) {
			if name == "ksdiff" {
				return "/opt/homebrew/bin/ksdiff", nil
			}
			return "", errors.New("not found")
		},
		Getenv: func(key string) string {
			if key == "HOME" {
				return "/Users/alice"
			}
			return ""
		},
		Stat: func(path string) (os.FileInfo, error) {
			switch path {
			case "/Applications/Beyond Compare.app/Contents/MacOS/bcomp":
				return fakeFileInfo{name: "bcomp"}, nil
			case "/Users/alice/Applications/Cursor.app/Contents/Resources/app/bin/cursor":
				return fakeFileInfo{name: "cursor"}, nil
			case "/Applications/kdiff3.app/Contents/MacOS/kdiff3":
				// Directories must not be treated as executables.
				return fakeFileInfo{name: "kdiff3", isDir: true}, nil
			default:
				return nil, os.ErrNotExist
			}
		},
	}

	macTools := darwinDetector.Detect(nil)
	wantMac := map[string]string{
		"cursor":         "/Users/alice/Applications/Cursor.app/Contents/Resources/app/bin/cursor",
		"beyond-compare": "/Applications/Beyond Compare.app/Contents/MacOS/bcomp",
		"kaleidoscope":   "/opt/homebrew/bin/ksdiff",
	}
	if len(macTools) != len(wantMac) {
		t.Fatalf("darwin Detect found %d tools (%+v), want %d", len(macTools), macTools, len(wantMac))
	}
	for _, tool := range macTools {
		if tool.Path != wantMac[tool.ID] {
			t.Errorf("darwin tool %q path = %q, want %q", tool.ID, tool.Path, wantMac[tool.ID])
		}
		if tool.ID == CustomID {
			t.Error("Detect must never auto-detect Custom preset")
		}
	}

	// Windows detection: PATH + ProgramFiles + LocalAppData with backslash normalization.
	winDetector := Detector{
		GOOS: "windows",
		LookPath: func(name string) (string, error) {
			if name == "code" {
				return `C:\Tools\VSCode\bin\code.cmd`, nil
			}
			return "", errors.New("not found")
		},
		Getenv: func(key string) string {
			switch key {
			case "ProgramFiles":
				return `C:\Program Files`
			case "ProgramFiles(x86)":
				return `C:\Program Files (x86)`
			case "LOCALAPPDATA":
				return `C:\Users\Alice\AppData\Local`
			}
			return ""
		},
		Stat: func(path string) (os.FileInfo, error) {
			switch path {
			case `C:\Program Files\WinMerge\WinMergeU.exe`:
				return fakeFileInfo{name: "WinMergeU.exe"}, nil
			case `C:\Users\Alice\AppData\Local\Programs\Meld\Meld.exe`:
				return fakeFileInfo{name: "Meld.exe"}, nil
			default:
				return nil, os.ErrNotExist
			}
		},
	}

	winTools := winDetector.Detect(nil)
	wantWin := map[string]string{
		"vscode":   `C:\Tools\VSCode\bin\code.cmd`,
		"meld":     `C:\Users\Alice\AppData\Local\Programs\Meld\Meld.exe`,
		"winmerge": `C:\Program Files\WinMerge\WinMergeU.exe`,
	}
	if len(winTools) != len(wantWin) {
		t.Fatalf("windows Detect found %d tools (%+v), want %d", len(winTools), winTools, len(wantWin))
	}
	for _, tool := range winTools {
		if tool.Path != wantWin[tool.ID] {
			t.Errorf("windows tool %q path = %q, want %q", tool.ID, tool.Path, wantWin[tool.ID])
		}
	}

	// Linux detection: PATH + /usr/bin fallback.
	linuxDetector := Detector{
		GOOS: "linux",
		LookPath: func(name string) (string, error) {
			if name == "meld" {
				return "/usr/bin/meld", nil
			}
			return "", errors.New("not found")
		},
		Getenv: func(string) string { return "" },
		Stat: func(path string) (os.FileInfo, error) {
			if path == "/usr/bin/kdiff3" {
				return fakeFileInfo{name: "kdiff3"}, nil
			}
			return nil, os.ErrNotExist
		},
	}
	linuxTools := linuxDetector.Detect(nil)
	if len(linuxTools) != 2 || linuxTools[0].ID != "kdiff3" || linuxTools[1].ID != "meld" {
		t.Fatalf("linux Detect = %+v, want [kdiff3, meld]", linuxTools)
	}

	// ResolveDiffTool / ResolveMergeTool preference and fallback.
	if got := ResolveDiffTool(winTools, "winmerge"); got == nil || got.ID != "winmerge" {
		t.Fatalf("ResolveDiffTool(winmerge) = %+v", got)
	}
	if got := ResolveMergeTool(winTools, "missing"); got == nil || got.ID != "vscode" {
		t.Fatalf("ResolveMergeTool(missing) fallback = %+v, want vscode", got)
	}
	if got := ResolveDiffTool(nil, "vscode"); got != nil {
		t.Fatalf("ResolveDiffTool(nil) = %+v, want nil", got)
	}
}

func TestDiffAndMergeArgsExpansion(t *testing.T) {
	vscodePreset, _ := PresetByID("vscode")
	vscode := Tool{
		ID:            vscodePreset.ID,
		Name:          vscodePreset.Name,
		Path:          "/usr/bin/code",
		SupportsDiff:  vscodePreset.SupportsDiff,
		SupportsMerge: vscodePreset.SupportsMerge,
		DiffArgs:      vscodePreset.DiffArgs,
		MergeArgs:     vscodePreset.MergeArgs,
	}

	// Spaces, shell metacharacters, and placeholder-like text inside local path
	// must pass through verbatim without re-expansion.
	local := `/tmp/my dir/$REMOTE; rm -rf.go`
	remote := `/tmp/other dir/file "quoted".go`
	diffArgs, err := DiffArgs(vscode, local, remote)
	if err != nil {
		t.Fatalf("DiffArgs failed: %v", err)
	}
	wantDiff := []string{"--wait", "--diff", local, remote}
	if !slices.Equal(diffArgs, wantDiff) {
		t.Fatalf("DiffArgs = %#v, want %#v", diffArgs, wantDiff)
	}

	// Kaleidoscope 3-way merge argument layout.
	ksPreset, _ := PresetByID("kaleidoscope")
	ks := Tool{
		ID:            ksPreset.ID,
		Name:          ksPreset.Name,
		Path:          "/usr/local/bin/ksdiff",
		SupportsDiff:  ksPreset.SupportsDiff,
		SupportsMerge: ksPreset.SupportsMerge,
		DiffArgs:      ksPreset.DiffArgs,
		MergeArgs:     ksPreset.MergeArgs,
	}
	mergeArgs, err := MergeArgs(ks, "/tmp/base.go", "/tmp/local.go", "/tmp/remote.go", "/tmp/merged.go")
	if err != nil {
		t.Fatalf("MergeArgs failed: %v", err)
	}
	wantMerge := []string{"--merge", "--output", "/tmp/merged.go", "--base", "/tmp/base.go", "--", "/tmp/local.go", "/tmp/remote.go"}
	if !slices.Equal(mergeArgs, wantMerge) {
		t.Fatalf("MergeArgs = %#v, want %#v", mergeArgs, wantMerge)
	}

	// Custom tool with string argument templates (quotes, braced vars, Windows backslash path).
	custom := CustomTool(
		"My Diff",
		`C:\Tools\mydiff.exe`,
		`--title "Left vs \"Right\"" --left=${LOCAL} --right "$REMOTE" 'extra arg'`,
		`-m "$BASE" "$LOCAL" "$REMOTE" -o "${MERGED}"`,
	)
	cDiff, err := DiffArgs(custom, `C:\work\a b.go`, `C:\work\c d.go`)
	if err != nil {
		t.Fatalf("Custom DiffArgs failed: %v", err)
	}
	wantCDiff := []string{"--title", `Left vs "Right"`, `--left=C:\work\a b.go`, "--right", `C:\work\c d.go`, "extra arg"}
	if !slices.Equal(cDiff, wantCDiff) {
		t.Fatalf("Custom DiffArgs = %#v, want %#v", cDiff, wantCDiff)
	}

	// Empty base path is permitted for add/add merge conflicts.
	cMerge, err := MergeArgs(custom, "", "/l.go", "/r.go", "/m.go")
	if err != nil {
		t.Fatalf("Custom MergeArgs failed: %v", err)
	}
	wantCMerge := []string{"-m", "", "/l.go", "/r.go", "-o", "/m.go"}
	if !slices.Equal(cMerge, wantCMerge) {
		t.Fatalf("Custom MergeArgs = %#v, want %#v", cMerge, wantCMerge)
	}

	// Error cases.
	if _, err := DiffArgs(Tool{Name: "NoDiff", SupportsDiff: false}, "/a", "/b"); !errors.Is(err, ErrDiffUnsupported) {
		t.Errorf("expected ErrDiffUnsupported, got %v", err)
	}
	if _, err := MergeArgs(Tool{Name: "NoMerge", SupportsMerge: false}, "/b", "/l", "/r", "/m"); !errors.Is(err, ErrMergeUnsupported) {
		t.Errorf("expected ErrMergeUnsupported, got %v", err)
	}
	if _, err := DiffArgs(vscode, "", "/b"); !errors.Is(err, ErrMissingPath) {
		t.Errorf("expected ErrMissingPath, got %v", err)
	}
	if _, err := MergeArgs(vscode, "/b", "/l", "/r", ""); !errors.Is(err, ErrMissingPath) {
		t.Errorf("expected ErrMissingPath, got %v", err)
	}
	badQuote := CustomTool("Bad", "/bin/tool", `--diff "$LOCAL`, "")
	if _, err := DiffArgs(badQuote, "/a", "/b"); !errors.Is(err, ErrUnclosedQuote) {
		t.Errorf("expected ErrUnclosedQuote, got %v", err)
	}
	if _, err := DiffArgs(vscode, "/a\x00b", "/c"); !errors.Is(err, ErrNullByte) {
		t.Errorf("expected ErrNullByte, got %v", err)
	}
}

func TestLaunchDiffAndMergeWithMockRunner(t *testing.T) {
	var gotPath string
	var gotArgs []string
	var gotCtx context.Context
	mockRunner := func(ctx context.Context, path string, args []string) error {
		gotCtx = ctx
		gotPath = path
		gotArgs = slices.Clone(args)
		return nil
	}

	p, _ := PresetByID("beyond-compare")
	tool := Tool{
		ID:            p.ID,
		Name:          p.Name,
		Path:          "/usr/local/bin/bcomp",
		SupportsDiff:  p.SupportsDiff,
		SupportsMerge: p.SupportsMerge,
		DiffArgs:      p.DiffArgs,
		MergeArgs:     p.MergeArgs,
		Run:           mockRunner,
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	// Top-level LaunchDiff uses tool.Run.
	if err := LaunchDiff(ctx, tool, "/tmp/left.go", "/tmp/right.go"); err != nil {
		t.Fatalf("LaunchDiff failed: %v", err)
	}
	if gotCtx != ctx || gotPath != "/usr/local/bin/bcomp" || !slices.Equal(gotArgs, []string{"/tmp/left.go", "/tmp/right.go"}) {
		t.Fatalf("LaunchDiff invoked (%q, %#v)", gotPath, gotArgs)
	}

	// Launcher.LaunchMerge overrides runner and propagates runner errors.
	wantErr := errors.New("tool exited with status 1")
	launcher := Launcher{
		Run: func(ctx context.Context, path string, args []string) error {
			gotPath = path
			gotArgs = slices.Clone(args)
			return wantErr
		},
	}
	err := launcher.LaunchMerge(ctx, tool, "/tmp/base.go", "/tmp/local.go", "/tmp/remote.go", "/tmp/merged.go")
	if !errors.Is(err, wantErr) {
		t.Fatalf("LaunchMerge err = %v, want %v", err, wantErr)
	}
	if !slices.Equal(gotArgs, []string{"/tmp/local.go", "/tmp/remote.go", "/tmp/base.go", "/tmp/merged.go"}) {
		t.Fatalf("LaunchMerge args = %#v", gotArgs)
	}

	// Empty executable path fails before calling runner.
	toolNoPath := tool
	toolNoPath.Path = ""
	if err := LaunchDiff(ctx, toolNoPath, "/a", "/b"); !errors.Is(err, ErrEmptyToolPath) {
		t.Fatalf("expected ErrEmptyToolPath, got %v", err)
	}
}

func TestWriteTempPair(t *testing.T) {
	baseDir := t.TempDir()
	leftBytes := []byte("package main\nfunc old() {}\n")
	rightBytes := []byte("package main\nfunc next() {}\n")

	// Same filename on both sides + path traversal attempts must stay isolated
	// inside baseDir without colliding.
	pair, err := WriteTempPair(baseDir, "diff/commit:1", "../../apps/onegit/main.go", leftBytes, `apps\onegit\main.go`, rightBytes)
	if err != nil {
		t.Fatalf("WriteTempPair failed: %v", err)
	}
	if !strings.HasPrefix(pair.Dir, baseDir) {
		t.Fatalf("pair.Dir %q escaped baseDir %q", pair.Dir, baseDir)
	}
	if pair.LeftPath == pair.RightPath {
		t.Fatalf("LeftPath and RightPath collided: %q", pair.LeftPath)
	}
	if filepath.Base(pair.LeftPath) != "main.go" || filepath.Base(pair.RightPath) != "main.go" {
		t.Fatalf("expected preserved basenames main.go, got %q and %q", pair.LeftPath, pair.RightPath)
	}

	gotLeft, err := os.ReadFile(pair.LeftPath)
	if err != nil || !bytes.Equal(gotLeft, leftBytes) {
		t.Fatalf("ReadFile(LeftPath) = (%q, %v)", gotLeft, err)
	}
	gotRight, err := os.ReadFile(pair.RightPath)
	if err != nil || !bytes.Equal(gotRight, rightBytes) {
		t.Fatalf("ReadFile(RightPath) = (%q, %v)", gotRight, err)
	}

	// Sanitization of forbidden characters and empty names.
	pairSanitized, err := WriteTempPair(baseDir, "", "", []byte("a"), `bad:name*?.txt`, []byte("b"))
	if err != nil {
		t.Fatalf("WriteTempPair sanitized failed: %v", err)
	}
	if filepath.Base(pairSanitized.LeftPath) != "left" {
		t.Errorf("empty leftName base = %q, want left", filepath.Base(pairSanitized.LeftPath))
	}
	if strings.ContainsAny(filepath.Base(pairSanitized.RightPath), `:*?`) {
		t.Errorf("forbidden characters remained in %q", pairSanitized.RightPath)
	}

	if err := pair.Cleanup(); err != nil {
		t.Fatalf("Cleanup failed: %v", err)
	}
	if _, err := os.Stat(pair.Dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("pair.Dir still exists after Cleanup: %v", err)
	}
	if err := pairSanitized.Cleanup(); err != nil {
		t.Fatalf("second Cleanup failed: %v", err)
	}
}
