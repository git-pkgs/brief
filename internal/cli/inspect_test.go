package cli

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	stdbin "encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/git-pkgs/archives"
	"github.com/git-pkgs/magic"
	"github.com/klauspost/compress/zstd"
	"github.com/ulikunitz/xz"

	"github.com/git-pkgs/brief"
	"github.com/git-pkgs/brief/binary"
	"github.com/git-pkgs/brief/report"
)

const inspectCondaHelperEnv = "BRIEF_INSPECT_CONDA_HELPER"

func TestInspectMarkdownCommand(t *testing.T) {
	const helperEnv = "BRIEF_INSPECT_MARKDOWN_HELPER"
	if mode := os.Getenv(helperEnv); mode != "" {
		for i, arg := range os.Args {
			if arg == "--" {
				if mode == "auto" {
					Run(os.Args[i+1:])
				} else {
					Run(append([]string{"inspect"}, os.Args[i+1:]...))
				}
				os.Exit(0)
			}
		}
		t.Fatal("missing helper arguments")
	}

	path := writeZip(t, map[string]string{"README.txt": "example package\n"})
	for _, mode := range []string{"explicit", "auto"} {
		for _, flags := range [][]string{{"--markdown"}, {"--markdown", "--json"}, {"--markdown", "--human"}} {
			t.Run(mode+strings.Join(flags, ""), func(t *testing.T) {
				args := append([]string{"-test.run=^TestInspectMarkdownCommand$", "--"}, flags...)
				cmd := exec.Command(os.Args[0], append(args, path)...)
				cmd.Env = append(os.Environ(), helperEnv+"="+mode)
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("inspect failed: %v\n%s", err, out)
				}
				if !bytes.HasPrefix(out, []byte("# brief ")) || !bytes.Contains(out, []byte("**Format:** zip")) {
					t.Fatalf("expected Markdown artifact output, got:\n%s", out)
				}
			})
		}
	}
}

func TestInspectPathBareObject(t *testing.T) {
	bin := buildHello(t, runtime.GOOS, runtime.GOARCH)

	art, err := inspectPath(bin)
	if err != nil {
		t.Fatal(err)
	}
	if art.Format != hostObjectFormat() {
		t.Fatalf("Format = %q, want %q", art.Format, hostObjectFormat())
	}
	if art.Entries != 0 {
		t.Fatalf("Entries = %d, want 0 for bare object", art.Entries)
	}
	if art.SHA256 == "" {
		t.Fatal("SHA256 not set for bare object")
	}
	if len(art.NativeObjects) != 1 {
		t.Fatalf("NativeObjects = %d, want 1", len(art.NativeObjects))
	}
	obj := art.NativeObjects[0]
	if obj.Arch != runtime.GOARCH {
		t.Fatalf("Arch = %q, want %q", obj.Arch, runtime.GOARCH)
	}
	if obj.Go == nil || obj.Go.Path != "github.com/git-pkgs/brief/binary/testdata/hello" {
		t.Fatalf("Go = %+v, want testdata/hello module path", obj.Go)
	}

	// JSON round-trip.
	var buf bytes.Buffer
	if err := report.ArtifactJSON(&buf, art); err != nil {
		t.Fatal(err)
	}
	var back brief.Artifact
	if err := json.Unmarshal(buf.Bytes(), &back); err != nil {
		t.Fatalf("ArtifactJSON output does not decode: %v", err)
	}
	if back.NativeObjects[0].Arch != obj.Arch {
		t.Fatalf("round-trip Arch = %q, want %q", back.NativeObjects[0].Arch, obj.Arch)
	}
}

func TestInspectPathPEHeaderBeyondMagicPrefix(t *testing.T) {
	path := writeLargeStubPE(t)
	if !shouldAutoInspect(path) {
		t.Fatal("PE with a large DOS stub should auto-inspect")
	}

	art, err := inspectPath(path)
	if err != nil {
		t.Fatal(err)
	}
	if art.Format != magic.FormatPE {
		t.Fatalf("Format = %q, want %q", art.Format, magic.FormatPE)
	}
	if len(art.NativeObjects) != 1 || art.NativeObjects[0].Format != magic.FormatPE {
		t.Fatalf("NativeObjects = %+v, want one PE object", art.NativeObjects)
	}
}

func TestInspectPathArchivePEHeaderBeyondMagicPrefix(t *testing.T) {
	pe := writeLargeStubPE(t)
	archive := writeZip(t, map[string]string{"bin/large-stub.exe": pe})

	art, err := inspectPath(archive)
	if err != nil {
		t.Fatal(err)
	}
	if len(art.NativeObjects) != 1 || art.NativeObjects[0].Format != magic.FormatPE {
		t.Fatalf("NativeObjects = %+v, want one PE object", art.NativeObjects)
	}
}

func TestInspectPathArchive(t *testing.T) {
	if testing.Short() {
		t.Skip("cross-compilation skipped in -short")
	}

	// Put objects for two different formats in one zip alongside a text
	// file so both the native-object filter and multi-entry sort are
	// exercised.
	elf := buildHello(t, "linux", "amd64")
	pe := buildHello(t, "windows", "amd64")
	archive := writeZip(t, map[string]string{
		"README.txt":      "not a binary\n",
		"lib/hello.so":    elf,
		"bin/hello.exe":   pe,
		"nested/deep.txt": "still not a binary\n",
	})

	art, err := inspectPath(archive)
	if err != nil {
		t.Fatal(err)
	}
	if art.Format != "zip" {
		t.Fatalf("Format = %q, want zip", art.Format)
	}
	if art.SHA256 == "" {
		t.Fatal("SHA256 not set for archive")
	}
	if art.Entries != 4 {
		t.Fatalf("Entries = %d, want 4", art.Entries)
	}
	if len(art.NativeObjects) != 2 {
		t.Fatalf("NativeObjects = %d, want 2", len(art.NativeObjects))
	}
	// Sorted by archive path.
	if art.NativeObjects[0].Path != "bin/hello.exe" || art.NativeObjects[0].Format != "pe" {
		t.Fatalf("NativeObjects[0] = %+v, want bin/hello.exe pe", art.NativeObjects[0])
	}
	if art.NativeObjects[1].Path != "lib/hello.so" || art.NativeObjects[1].Format != "elf" {
		t.Fatalf("NativeObjects[1] = %+v, want lib/hello.so elf", art.NativeObjects[1])
	}
}

func TestInspectPathTarZstd(t *testing.T) {
	bin := buildHello(t, runtime.GOOS, runtime.GOARCH)
	archive := writeTarZstd(t, map[string]string{
		"bin/hello":  bin,
		"README.txt": "plain text\n",
	})

	if !shouldAutoInspect(archive) {
		t.Fatal("zstd tar should auto-inspect")
	}
	art, err := inspectPath(archive)
	if err != nil {
		t.Fatal(err)
	}
	if art.Format != magic.FormatZstd {
		t.Fatalf("Format = %q, want %q", art.Format, magic.FormatZstd)
	}
	if art.Entries != 2 {
		t.Fatalf("Entries = %d, want 2", art.Entries)
	}
	if len(art.NativeObjects) != 1 || art.NativeObjects[0].Path != "bin/hello" {
		t.Fatalf("NativeObjects = %+v, want bin/hello", art.NativeObjects)
	}
}

func TestInspectCondaCommand(t *testing.T) {
	if archive := os.Getenv(inspectCondaHelperEnv); archive != "" {
		Run([]string{"inspect", "-json", archive})
		os.Exit(0)
	}

	bin := buildHello(t, runtime.GOOS, runtime.GOARCH)
	archive := writeConda(t,
		map[string]string{"bin/hello": bin},
		map[string]string{"info/index.json": `{"name":"hello"}`},
	)

	cmd := exec.Command(os.Args[0], "-test.run=^TestInspectCondaCommand$")
	cmd.Env = append(os.Environ(), inspectCondaHelperEnv+"="+archive)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("inspect command failed: %v", err)
	}
	var art brief.Artifact
	if err := json.Unmarshal(out, &art); err != nil {
		t.Fatalf("parsing inspect output: %v\n%s", err, out)
	}
	if art.Format != magic.FormatZIP {
		t.Fatalf("Format = %q, want %q", art.Format, magic.FormatZIP)
	}
	if art.Entries != 2 {
		t.Fatalf("Entries = %d, want 2 merged conda entries", art.Entries)
	}
	if len(art.NativeObjects) != 1 || art.NativeObjects[0].Path != "bin/hello" {
		t.Fatalf("NativeObjects = %+v, want bin/hello", art.NativeObjects)
	}
}

func TestInspectTarGlobalPAXHeader(t *testing.T) {
	const helperEnv = "BRIEF_INSPECT_PAX_HELPER"
	if archive := os.Getenv(helperEnv); archive != "" {
		Run([]string{"inspect", "-json", archive})
		os.Exit(0)
	}
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	if err := tw.WriteHeader(&tar.Header{
		Name: "pax_global_header", Typeflag: tar.TypeXGlobalHeader,
		PAXRecords: map[string]string{"comment": "archive metadata"},
	}); err != nil {
		t.Fatal(err)
	}
	const content = "# Example project\n"
	if err := tw.WriteHeader(&tar.Header{Name: "README.md", Mode: 0o644, Size: int64(len(content))}); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(tw, content); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "fixture.tar")
	if err := os.WriteFile(archive, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestInspectTarGlobalPAXHeader$")
	cmd.Env = append(os.Environ(), helperEnv+"="+archive)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("inspect failed: %v", err)
	}
	var art brief.Artifact
	if err := json.Unmarshal(out, &art); err != nil {
		t.Fatalf("parsing inspect output: %v\n%s", err, out)
	}
	if art.Format != magic.FormatTAR || art.Entries != 1 {
		t.Fatalf("format = %q, entries = %d, want tar with one file", art.Format, art.Entries)
	}
}

func TestInspectPathUsesDetectedArchiveFormat(t *testing.T) {
	archive := writeZip(t, map[string]string{
		"README.txt": "zip content\n",
	})
	mislabeled := filepath.Join(filepath.Dir(archive), "fixture.tar.gz")
	if err := os.Rename(archive, mislabeled); err != nil {
		t.Fatal(err)
	}

	art, err := inspectPath(mislabeled)
	if err != nil {
		t.Fatal(err)
	}
	if art.Format != "zip" {
		t.Fatalf("Format = %q, want zip", art.Format)
	}
	if art.Entries != 1 {
		t.Fatalf("Entries = %d, want 1", art.Entries)
	}
}

func TestInspectPathRejectsDuplicateArchivePaths(t *testing.T) {
	archive := writeDuplicateZip(t)
	if _, err := inspectPath(archive); !errors.Is(err, errArchiveDuplicatePath) {
		t.Fatalf("inspectPath error = %v, want errArchiveDuplicatePath", err)
	}
}

func TestInspectPathHandlesRestrictiveArchiveModes(t *testing.T) {
	t.Run("file", func(t *testing.T) {
		archive := writeModeTar(t, []tarEntry{
			{name: "locked", mode: 0, content: "plain text\n"},
		})
		art, err := inspectPath(archive)
		if err != nil {
			t.Fatal(err)
		}
		if art.Entries != 1 {
			t.Fatalf("Entries = %d, want 1", art.Entries)
		}
	})

	t.Run("directory", func(t *testing.T) {
		archive := writeModeTar(t, []tarEntry{
			{name: "locked/", mode: 0, directory: true},
			{name: "locked/file", mode: 0o600, content: "plain text\n"},
		})
		art, err := inspectPath(archive)
		if err != nil {
			t.Fatal(err)
		}
		if art.Entries != 1 {
			t.Fatalf("Entries = %d, want 1", art.Entries)
		}
	})
}

func TestInspectPathCaseDistinctArchiveEntries(t *testing.T) {
	archive := writeZip(t, map[string]string{"A": "one", "a": "two"})
	caseInsensitive, err := filesystemCaseInsensitive(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	art, err := inspectPath(archive)
	if caseInsensitive {
		if !errors.Is(err, errArchiveDuplicatePath) {
			t.Fatalf("inspectPath error = %v, want errArchiveDuplicatePath", err)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if art.Entries != 2 {
		t.Fatalf("Entries = %d, want 2", art.Entries)
	}
}

func TestArchiveInputLimits(t *testing.T) {
	t.Run("input bytes", func(t *testing.T) {
		err := checkArchiveInputSize(maxArchiveInputBytes + 1)
		if !errors.Is(err, errArchiveLimit) {
			t.Fatalf("checkArchiveInputSize error = %v, want errArchiveLimit", err)
		}
	})

	t.Run("streamed input bytes", func(t *testing.T) {
		r := newArchiveInputLimitReader(strings.NewReader("1234"), 3)
		if _, err := io.ReadAll(r); !errors.Is(err, errArchiveLimit) {
			t.Fatalf("ReadAll error = %v, want errArchiveLimit", err)
		}
	})
}

func TestArchivePreflightLimits(t *testing.T) {
	t.Run("zip entry preflight", func(t *testing.T) {
		archive := writeZip(t, map[string]string{"a": "one", "b": "two"})
		data, err := os.ReadFile(archive)
		if err != nil {
			t.Fatal(err)
		}
		end := bytes.LastIndex(data, []byte{'P', 'K', 0x05, 0x06})
		if end < 0 {
			t.Fatal("zip end record not found")
		}
		// Advertise one record even though the central directory contains two.
		// The preflight must scan headers instead of trusting this count.
		stdbin.LittleEndian.PutUint16(data[end+8:end+10], 1)
		stdbin.LittleEndian.PutUint16(data[end+10:end+12], 1)
		if err := os.WriteFile(archive, data, 0o644); err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(archive)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = f.Close() }()
		if err := preflightArtifactArchive(f, archive, magic.FormatZIP, 1, 10); !errors.Is(err, errArchiveLimit) {
			t.Fatalf("preflightArtifactArchive error = %v, want errArchiveLimit", err)
		}
	})

	t.Run("empty zip preflight", func(t *testing.T) {
		archive := writeZip(t, map[string]string{})
		f, err := os.Open(archive)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = f.Close() }()
		if err := preflightArtifactArchive(f, archive, magic.FormatZIP, 1, 10); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("tar entry preflight", func(t *testing.T) {
		archive := writeTar(t, map[string]string{"a": "one", "b": "two"})
		f, err := os.Open(archive)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = f.Close() }()
		if err := preflightArtifactArchive(f, archive, magic.FormatTAR, 1, 10); !errors.Is(err, errArchiveLimit) {
			t.Fatalf("preflightArtifactArchive error = %v, want errArchiveLimit", err)
		}
	})

	t.Run("zstd tar entry preflight", func(t *testing.T) {
		archive := writeTarZstd(t, map[string]string{"a": "one", "b": "two"})
		f, err := os.Open(archive)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = f.Close() }()
		if err := preflightArtifactArchive(f, archive, magic.FormatZstd, 1, 10); !errors.Is(err, errArchiveLimit) {
			t.Fatalf("preflightArtifactArchive error = %v, want errArchiveLimit", err)
		}
	})

	t.Run("gem nested tar preflight", func(t *testing.T) {
		archive := writeGem(t, map[string]string{"a": "one", "b": "two"})
		f, err := os.Open(archive)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = f.Close() }()
		if err := preflightArtifactArchive(f, archive, magic.FormatTAR, 1, 1<<20); !errors.Is(err, errArchiveLimit) {
			t.Fatalf("preflightArtifactArchive error = %v, want errArchiveLimit", err)
		}
	})
}

func TestReadZIP64DirectoryEnd(t *testing.T) {
	data := make([]byte, zipDirectory64EndLen+zipDirectory64LocLen+zipDirectoryEndLen)

	zip64End := data[:zipDirectory64EndLen]
	stdbin.LittleEndian.PutUint32(zip64End[:4], zipDirectory64EndSignature)
	stdbin.LittleEndian.PutUint64(zip64End[4:12], zipDirectory64EndLen-12)
	stdbin.LittleEndian.PutUint64(zip64End[24:32], 2)
	stdbin.LittleEndian.PutUint64(zip64End[32:40], 2)
	stdbin.LittleEndian.PutUint64(zip64End[40:48], 123)
	stdbin.LittleEndian.PutUint64(zip64End[48:56], 456)

	locator := data[zipDirectory64EndLen : zipDirectory64EndLen+zipDirectory64LocLen]
	stdbin.LittleEndian.PutUint32(locator[:4], zipDirectory64LocSignature)
	stdbin.LittleEndian.PutUint64(locator[8:16], 0)
	stdbin.LittleEndian.PutUint32(locator[16:20], 1)

	classicEnd := data[len(data)-zipDirectoryEndLen:]
	stdbin.LittleEndian.PutUint32(classicEnd[:4], zipDirectoryEndSignature)
	stdbin.LittleEndian.PutUint16(classicEnd[8:10], zipUint16Max)
	stdbin.LittleEndian.PutUint16(classicEnd[10:12], zipUint16Max)
	stdbin.LittleEndian.PutUint32(classicEnd[12:16], zipUint32Max)
	stdbin.LittleEndian.PutUint32(classicEnd[16:20], zipUint32Max)

	end, err := readZIPDirectoryEnd(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if end.offset != 0 || end.directoryRecords != 2 || end.directorySize != 123 || end.directoryOffset != 456 {
		t.Fatalf("readZIPDirectoryEnd = %+v, want offset 0, 2 records, size 123, offset 456", end)
	}
}

func TestXZArchivePreflight(t *testing.T) {
	t.Run("valid dictionary", func(t *testing.T) {
		archive := writeTarXZ(t, map[string]string{"file": "plain text\n"})
		art, err := inspectPath(archive)
		if err != nil {
			t.Fatal(err)
		}
		if art.Entries != 1 {
			t.Fatalf("Entries = %d, want 1", art.Entries)
		}
	})

	t.Run("multiple blocks", func(t *testing.T) {
		archive := writeTarXZWithBlockSize(t, map[string]string{
			"file": strings.Repeat("plain text\n", 1_000),
		}, 512)
		art, err := inspectPath(archive)
		if err != nil {
			t.Fatal(err)
		}
		if art.Entries != 1 {
			t.Fatalf("Entries = %d, want 1", art.Entries)
		}
	})

	t.Run("oversized dictionary", func(t *testing.T) {
		archive := writeTarXZ(t, map[string]string{"file": "plain text\n"})
		setFirstXZDictionaryCode(t, archive, 40)
		f, err := os.Open(archive)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = f.Close() }()
		if err := preflightArtifactArchive(f, archive, magic.FormatXZ, 10, 10); !errors.Is(err, errArchiveLimit) {
			t.Fatalf("preflightArtifactArchive error = %v, want errArchiveLimit", err)
		}
	})
}

func TestArchiveReaderLimits(t *testing.T) {
	t.Run("entry count", func(t *testing.T) {
		r := &fakeArchiveReader{entries: []archives.FileInfo{
			{Path: "a", Size: 1},
			{Path: "b", Size: 1},
		}}
		if _, err := newArchiveLimitReader(r, 1, 10, false); !errors.Is(err, errArchiveLimit) {
			t.Fatalf("newArchiveLimitReader error = %v, want errArchiveLimit", err)
		}
	})

	t.Run("normalized duplicate paths", func(t *testing.T) {
		r := &fakeArchiveReader{entries: []archives.FileInfo{
			{Path: "entry", Size: 1},
			{Path: "./entry", Size: 1},
		}}
		if _, err := newArchiveLimitReader(r, 2, 10, false); !errors.Is(err, errArchiveDuplicatePath) {
			t.Fatalf("newArchiveLimitReader error = %v, want errArchiveDuplicatePath", err)
		}
	})

	t.Run("case-insensitive duplicate paths", func(t *testing.T) {
		r := &fakeArchiveReader{entries: []archives.FileInfo{
			{Path: "Entry", Size: 1},
			{Path: "entry", Size: 1},
		}}
		if _, err := newArchiveLimitReader(r, 2, 10, true); !errors.Is(err, errArchiveDuplicatePath) {
			t.Fatalf("newArchiveLimitReader error = %v, want errArchiveDuplicatePath", err)
		}
	})

	t.Run("declared bytes", func(t *testing.T) {
		r := &fakeArchiveReader{entries: []archives.FileInfo{{Path: "a", Size: 4}}}
		if _, err := newArchiveLimitReader(r, 1, 3, false); !errors.Is(err, errArchiveLimit) {
			t.Fatalf("newArchiveLimitReader error = %v, want errArchiveLimit", err)
		}
	})

	t.Run("actual bytes", func(t *testing.T) {
		r := &fakeArchiveReader{
			entries:  []archives.FileInfo{{Path: "a", Size: 1}},
			contents: map[string][]byte{"a": []byte("1234")},
		}
		limited, err := newArchiveLimitReader(r, 1, 3, false)
		if err != nil {
			t.Fatal(err)
		}
		if err := archives.ExtractAll(limited, t.TempDir()); !errors.Is(err, errArchiveLimit) {
			t.Fatalf("ExtractAll error = %v, want errArchiveLimit", err)
		}
	})
}

func TestAccessibleArchiveEntries(t *testing.T) {
	entries := []archives.FileInfo{
		{Path: "locked", IsDir: true, Mode: 0, HasMode: true},
		{Path: "default", IsDir: true},
		{Path: "file", Mode: 0, HasMode: true},
	}
	accessible := accessibleArchiveEntries(entries)

	if got := fs.FileMode(accessible[0].Mode).Perm(); got != 0o700 {
		t.Fatalf("locked directory mode = %04o, want 0700", got)
	}
	if accessible[1].Mode != 0 || accessible[2].Mode != 0 {
		t.Fatalf("non-recorded or file modes changed: %+v", accessible)
	}
	if entries[0].Mode != 0 {
		t.Fatalf("input entry mode changed to %04o", entries[0].Mode)
	}
}

func TestInspectPathNotAnArtifact(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plain.txt")
	if err := os.WriteFile(path, []byte("hello world\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := inspectPath(path); err == nil {
		t.Fatal("plain text file was accepted")
	}
}

func TestShouldAutoInspect(t *testing.T) {
	dir := t.TempDir()
	if shouldAutoInspect(dir) {
		t.Fatal("directory should not auto-inspect")
	}

	text := filepath.Join(dir, "text")
	if err := os.WriteFile(text, []byte("plain\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if shouldAutoInspect(text) {
		t.Fatal("text file should not auto-inspect")
	}

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if !shouldAutoInspect(exe) {
		t.Fatal("test executable should auto-inspect")
	}

	if shouldAutoInspect(filepath.Join(dir, "missing")) {
		t.Fatal("missing file should not auto-inspect")
	}
}

func TestEnableInspectGC(t *testing.T) {
	original := debug.SetGCPercent(-1)
	t.Cleanup(func() { debug.SetGCPercent(original) })

	enableInspectGC()
	got := debug.SetGCPercent(-1)
	debug.SetGCPercent(got)
	if got != inspectGCPercent {
		t.Fatalf("GC percent = %d, want %d", got, inspectGCPercent)
	}
}

func TestArtifactHumanSanitizesObjectFields(t *testing.T) {
	// A malicious archive could carry ANSI escapes in a soname or dylib
	// path, or line breaks in any field; the human formatter must strip them.
	esc := "\x1b[31m"
	injected := "\nInjected: yes\t"
	art := &brief.Artifact{
		Version: "test",
		Path:    "x" + injected,
		Format:  "elf",
		NativeObjects: []binary.Object{{
			Path:     "evil" + esc + injected,
			Format:   "elf",
			SOName:   "lib" + esc + injected + "red.so",
			Needed:   []string{"lib" + esc + injected + ".so"},
			Producer: []string{"GCC" + esc + injected},
			Go:       &binary.GoBuild{Version: "go1" + esc + injected, Main: "m" + esc + injected},
			Static:   []binary.Hint{{Library: "z" + esc + injected, Match: esc + injected}},
		}},
	}
	var buf bytes.Buffer
	report.ArtifactHuman(&buf, art)
	out := buf.String()
	if strings.Contains(out, "\x1b") {
		t.Fatalf("ANSI escape leaked into human output:\n%s", out)
	}
	if strings.Contains(out, "\nInjected:") || strings.Contains(out, "\t") {
		t.Fatalf("line-breaking whitespace leaked into human output:\n%s", out)
	}
}

func BenchmarkInspectBareObject(b *testing.B) {
	bin := buildHello(b, runtime.GOOS, runtime.GOARCH)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := inspectPath(bin); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkInspectArchive(b *testing.B) {
	elf := buildHello(b, "linux", "amd64")
	entries := map[string]string{"lib/hello.so": elf}
	// Pad with text files so the per-entry sniff cost is measured against
	// a realistic ratio of source to native objects.
	for i := range 50 {
		entries[fmt.Sprintf("src/pkg/file%02d.py", i)] = "# comment\n"
	}
	archive := writeZip(b, entries)

	b.ReportAllocs()
	for b.Loop() {
		if _, err := inspectPath(archive); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkShouldAutoInspect(b *testing.B) {
	exe, err := os.Executable()
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		shouldAutoInspect(exe)
	}
}

// buildHello cross-compiles binary/testdata/hello for goos/goarch and returns
// the output path. Skips the calling test if the target toolchain is
// unavailable.
func buildHello(tb testing.TB, goos, goarch string) string {
	tb.Helper()
	out := filepath.Join(tb.TempDir(), "hello")
	if goos == "windows" {
		out += ".exe"
	}
	cmd := exec.Command("go", "build", "-ldflags=-s -w", "-o", out, "github.com/git-pkgs/brief/binary/testdata/hello")
	cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH="+goarch, "CGO_ENABLED=0")
	if b, err := cmd.CombinedOutput(); err != nil {
		tb.Skipf("cross-compile %s/%s: %v\n%s", goos, goarch, err, b)
	}
	return out
}

func writeLargeStubPE(tb testing.TB) string {
	tb.Helper()
	const headerOffset = 0x400
	data := make([]byte, headerOffset+24)
	copy(data[:2], "MZ")
	stdbin.LittleEndian.PutUint32(data[peHeaderOffsetAt:], headerOffset)
	copy(data[headerOffset:], []byte{'P', 'E', 0, 0})
	coff := data[headerOffset+peSignatureLen:]
	stdbin.LittleEndian.PutUint16(coff[0:2], 0x8664) // IMAGE_FILE_MACHINE_AMD64
	stdbin.LittleEndian.PutUint16(coff[18:20], 0x0002)

	path := filepath.Join(tb.TempDir(), "large-stub.exe")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		tb.Fatal(err)
	}
	return path
}

func writeDuplicateZip(tb testing.TB) string {
	tb.Helper()
	path := filepath.Join(tb.TempDir(), "duplicate.zip")
	f, err := os.Create(path)
	if err != nil {
		tb.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for _, content := range []string{"plain text\n", "second entry\n"} {
		w, err := zw.Create("entry")
		if err != nil {
			tb.Fatal(err)
		}
		if _, err := io.WriteString(w, content); err != nil {
			tb.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		tb.Fatal(err)
	}
	if err := f.Close(); err != nil {
		tb.Fatal(err)
	}
	return path
}

func writeTar(tb testing.TB, entries map[string]string) string {
	tb.Helper()
	path := filepath.Join(tb.TempDir(), "fixture.tar")
	f, err := os.Create(path)
	if err != nil {
		tb.Fatal(err)
	}
	tw := tar.NewWriter(f)
	for name, content := range entries {
		header := &tar.Header{Name: name, Mode: 0o644, Size: int64(len(content))}
		if err := tw.WriteHeader(header); err != nil {
			tb.Fatal(err)
		}
		if _, err := io.WriteString(tw, content); err != nil {
			tb.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		tb.Fatal(err)
	}
	if err := f.Close(); err != nil {
		tb.Fatal(err)
	}
	return path
}

func writeTarZstd(tb testing.TB, entries map[string]string) string {
	tb.Helper()
	path := filepath.Join(tb.TempDir(), "fixture.tar.zst")
	if err := os.WriteFile(path, tarZstdData(tb, entries), 0o644); err != nil {
		tb.Fatal(err)
	}
	return path
}

func tarZstdData(tb testing.TB, entries map[string]string) []byte {
	tb.Helper()
	var data bytes.Buffer
	zw, err := zstd.NewWriter(&data)
	if err != nil {
		tb.Fatal(err)
	}
	tw := tar.NewWriter(zw)
	for name, val := range entries {
		content := []byte(val)
		if fileData, err := os.ReadFile(val); err == nil {
			content = fileData
		}
		header := &tar.Header{Name: name, Mode: 0o644, Size: int64(len(content))}
		if err := tw.WriteHeader(header); err != nil {
			tb.Fatal(err)
		}
		if _, err := tw.Write(content); err != nil {
			tb.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		tb.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		tb.Fatal(err)
	}
	return data.Bytes()
}

func writeConda(tb testing.TB, packageEntries, infoEntries map[string]string) string {
	tb.Helper()
	path := filepath.Join(tb.TempDir(), "fixture.conda")
	f, err := os.Create(path)
	if err != nil {
		tb.Fatal(err)
	}
	zw := zip.NewWriter(f)
	members := []struct {
		name string
		data []byte
	}{
		{name: "metadata.json", data: []byte(`{"conda_pkg_format_version":2}`)},
		{name: "pkg-hello-1.0-0.tar.zst", data: tarZstdData(tb, packageEntries)},
		{name: "info-hello-1.0-0.tar.zst", data: tarZstdData(tb, infoEntries)},
	}
	for _, member := range members {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: member.name, Method: zip.Store})
		if err != nil {
			tb.Fatal(err)
		}
		if _, err := w.Write(member.data); err != nil {
			tb.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		tb.Fatal(err)
	}
	if err := f.Close(); err != nil {
		tb.Fatal(err)
	}
	return path
}

func writeGem(tb testing.TB, entries map[string]string) string {
	tb.Helper()

	var data bytes.Buffer
	gz := gzip.NewWriter(&data)
	tw := tar.NewWriter(gz)
	for name, content := range entries {
		header := &tar.Header{Name: name, Mode: 0o644, Size: int64(len(content))}
		if err := tw.WriteHeader(header); err != nil {
			tb.Fatal(err)
		}
		if _, err := io.WriteString(tw, content); err != nil {
			tb.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		tb.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		tb.Fatal(err)
	}

	path := filepath.Join(tb.TempDir(), "fixture.gem")
	f, err := os.Create(path)
	if err != nil {
		tb.Fatal(err)
	}
	outer := tar.NewWriter(f)
	header := &tar.Header{Name: "data.tar.gz", Mode: 0o644, Size: int64(data.Len())}
	if err := outer.WriteHeader(header); err != nil {
		tb.Fatal(err)
	}
	if _, err := data.WriteTo(outer); err != nil {
		tb.Fatal(err)
	}
	if err := outer.Close(); err != nil {
		tb.Fatal(err)
	}
	if err := f.Close(); err != nil {
		tb.Fatal(err)
	}
	return path
}

type tarEntry struct {
	name      string
	mode      int64
	content   string
	directory bool
}

func writeModeTar(tb testing.TB, entries []tarEntry) string {
	tb.Helper()
	path := filepath.Join(tb.TempDir(), "fixture.tar")
	f, err := os.Create(path)
	if err != nil {
		tb.Fatal(err)
	}
	tw := tar.NewWriter(f)
	for _, entry := range entries {
		typeflag := byte(tar.TypeReg)
		if entry.directory {
			typeflag = tar.TypeDir
		}
		header := &tar.Header{
			Name:     entry.name,
			Mode:     entry.mode,
			Size:     int64(len(entry.content)),
			Typeflag: typeflag,
		}
		if err := tw.WriteHeader(header); err != nil {
			tb.Fatal(err)
		}
		if _, err := io.WriteString(tw, entry.content); err != nil {
			tb.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		tb.Fatal(err)
	}
	if err := f.Close(); err != nil {
		tb.Fatal(err)
	}
	return path
}

func writeTarXZ(tb testing.TB, entries map[string]string) string {
	tb.Helper()
	return writeTarXZWithBlockSize(tb, entries, 0)
}

func writeTarXZWithBlockSize(tb testing.TB, entries map[string]string, blockSize int64) string {
	tb.Helper()
	path := filepath.Join(tb.TempDir(), "fixture.tar.xz")
	f, err := os.Create(path)
	if err != nil {
		tb.Fatal(err)
	}
	xw, err := xz.WriterConfig{DictCap: 1 << 20, BlockSize: blockSize}.NewWriter(f)
	if err != nil {
		tb.Fatal(err)
	}
	tw := tar.NewWriter(xw)
	for name, content := range entries {
		header := &tar.Header{Name: name, Mode: 0o644, Size: int64(len(content))}
		if err := tw.WriteHeader(header); err != nil {
			tb.Fatal(err)
		}
		if _, err := io.WriteString(tw, content); err != nil {
			tb.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		tb.Fatal(err)
	}
	if err := xw.Close(); err != nil {
		tb.Fatal(err)
	}
	if err := f.Close(); err != nil {
		tb.Fatal(err)
	}
	return path
}

func setFirstXZDictionaryCode(tb testing.TB, path string, code byte) {
	tb.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		tb.Fatal(err)
	}
	const xzStreamHeaderLen = 12
	if len(data) <= xzStreamHeaderLen {
		tb.Fatal("xz block header missing")
	}
	headerLen := (int(data[xzStreamHeaderLen]) + 1) * 4
	if headerLen < 12 || xzStreamHeaderLen+headerLen > len(data) {
		tb.Fatalf("invalid xz block header length %d", headerLen)
	}
	header := data[xzStreamHeaderLen : xzStreamHeaderLen+headerLen]
	if header[1] != 0 || header[2] != 0x21 || header[3] != 1 {
		tb.Fatalf("unexpected xz block header %x", header)
	}
	header[4] = code
	stdbin.LittleEndian.PutUint32(header[len(header)-4:], crc32.ChecksumIEEE(header[:len(header)-4]))
	if err := os.WriteFile(path, data, 0o644); err != nil {
		tb.Fatal(err)
	}
}

// writeZip creates a zip at a temp path. For each entry, if the value names an
// existing file its bytes are stored, otherwise the value itself is stored as
// literal content.
func writeZip(tb testing.TB, entries map[string]string) string {
	tb.Helper()
	path := filepath.Join(tb.TempDir(), "fixture.zip")
	f, err := os.Create(path)
	if err != nil {
		tb.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, val := range entries {
		w, err := zw.Create(name)
		if err != nil {
			tb.Fatal(err)
		}
		data := []byte(val)
		if b, err := os.ReadFile(val); err == nil {
			data = b
		}
		if _, err := w.Write(data); err != nil {
			tb.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		tb.Fatal(err)
	}
	if err := f.Close(); err != nil {
		tb.Fatal(err)
	}
	return path
}

func hostObjectFormat() string {
	switch runtime.GOOS {
	case "darwin", "ios":
		return "mach-o"
	case "windows":
		return "pe"
	default:
		return "elf"
	}
}

type fakeArchiveReader struct {
	entries  []archives.FileInfo
	contents map[string][]byte
}

func (r *fakeArchiveReader) List() ([]archives.FileInfo, error) {
	return r.entries, nil
}

func (r *fakeArchiveReader) ListDir(string) ([]archives.FileInfo, error) {
	return nil, nil
}

func (r *fakeArchiveReader) Extract(path string) (io.ReadCloser, error) {
	content, ok := r.contents[path]
	if !ok {
		return nil, fmt.Errorf("file not found: %s", path)
	}
	return io.NopCloser(bytes.NewReader(content)), nil
}

func (r *fakeArchiveReader) Hash(string) (string, error) {
	return "", nil
}

func (r *fakeArchiveReader) Close() error {
	return nil
}
