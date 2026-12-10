// Command items-merger merges patches into a Nadybot item data export and
// writes the export, its .version file and their SHA256SUMS entries.
package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type stringList []string

func (s *stringList) String() string     { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error { *s = append(*s, v); return nil }

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "items-merger:", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		basePath string
		outPath  string
		gz       bool
		patchArg stringList
	)
	flag.StringVar(&basePath, "base", "", "the export to patch (required)")
	flag.StringVar(&outPath, "out", "", "the export to write (required); <out>.version and SHA256SUMS are written next to it")
	flag.BoolVar(&gz, "gzip", false, "also write <out>.gz")
	flag.Var(&patchArg, "patch", "a patch file or glob; may be repeated")
	flag.Parse()
	if basePath == "" || outPath == "" || flag.NArg() > 0 {
		flag.Usage()
		return fmt.Errorf("--base and --out are required, positional arguments are not allowed")
	}

	files, err := expandPatches(patchArg)
	if err != nil {
		return err
	}
	base, err := LoadExport(basePath)
	if err != nil {
		return err
	}
	patches := make([]*Patch, 0, len(files))
	for _, file := range files {
		p, err := LoadPatch(file)
		if err != nil {
			return err
		}
		patches = append(patches, p)
	}
	if err := Merge(base, patches); err != nil {
		return err
	}

	var out bytes.Buffer
	if err := base.WriteCompact(&out); err != nil {
		return err
	}
	// The .version file goes last: bots download the export as soon as it
	// changes.
	if err := writeAtomic(outPath, out.Bytes()); err != nil {
		return err
	}
	if gz {
		var buf bytes.Buffer
		w, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
		w.Write(out.Bytes())
		if err := w.Close(); err != nil {
			return err
		}
		if err := writeAtomic(outPath+".gz", buf.Bytes()); err != nil {
			return err
		}
	}
	// Bots verify both the export and its .version file against SHA256SUMS.
	versionFile := []byte(base.Version + "\n")
	name := filepath.Base(outPath)
	sums := map[string]string{
		name:              sha256Hex(out.Bytes()),
		name + ".version": sha256Hex(versionFile),
	}
	if err := updateSHA256SUMS(filepath.Join(filepath.Dir(outPath), "SHA256SUMS"), sums); err != nil {
		return err
	}
	if err := writeAtomic(outPath+".version", versionFile); err != nil {
		return err
	}
	fmt.Printf("%s: version %s, %d templates, %d families, %d patches\n", outPath, base.Version, len(base.Templates), len(base.Families), len(patches))
	return nil
}

// expandPatches expands globs (each sorted by name) and rejects files given
// twice, since every patch file raises the version.
func expandPatches(args []string) ([]string, error) {
	var files []string
	seen := map[string]bool{}
	for _, arg := range args {
		matches, err := filepath.Glob(arg)
		if err != nil {
			return nil, fmt.Errorf("--patch %q: %w", arg, err)
		}
		if len(matches) == 0 {
			return nil, fmt.Errorf("--patch %q matches no file", arg)
		}
		sort.Strings(matches)
		for _, m := range matches {
			abs, err := filepath.Abs(m)
			if err != nil {
				return nil, err
			}
			if seen[abs] {
				return nil, fmt.Errorf("patch %s given twice", m)
			}
			seen[abs] = true
			files = append(files, m)
		}
	}
	return files, nil
}

func writeAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// updateSHA256SUMS sets the entries for the files in sums (name -> hash),
// replacing their old lines in place, appends missing ones in name order and
// keeps all other lines.
func updateSHA256SUMS(path string, sums map[string]string) error {
	var lines []string
	written := map[string]bool{}
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		l := sc.Text()
		if f := strings.Fields(l); len(f) == 2 {
			name := strings.TrimPrefix(f[1], "*")
			if hash, ok := sums[name]; ok {
				if !written[name] {
					lines = append(lines, hash+"  "+name)
					written[name] = true
				}
				continue
			}
		}
		lines = append(lines, l)
	}
	if err := sc.Err(); err != nil {
		return err
	}
	names := make([]string, 0, len(sums))
	for name := range sums {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if !written[name] {
			lines = append(lines, sums[name]+"  "+name)
		}
	}
	return writeAtomic(path, []byte(strings.Join(lines, "\n")+"\n"))
}
