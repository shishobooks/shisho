// Build the private A4 fixture manifest. Only names, lengths and checksums
// enter the image. Keep the independent XML extraction on the host.
package main

import (
	"archive/zip"
	"encoding/xml"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"io/fs"
	"log"
	"os"
	"strings"
)

var (
	errMember      = errors.New("expected a relative ASCII spine member")
	errPath        = errors.New("invalid card path")
	errSize        = errors.New("expected nonempty inputs totaling at most 4 MiB")
	errStar        = errors.New("literal asterisk conflicts with emphasis markers")
	errChapterSize = errors.New("chapter exceeds 128 KiB")
	errEmpty       = errors.New("no paragraphs in spine member")
)

func main() {
	if len(os.Args) == 3 && os.Args[1] == "--inventory" {
		entries, err := inventory(os.Args[2])
		if err != nil {
			log.Fatal(err)
		}
		fmt.Print(entries)
		return
	}
	if len(os.Args) == 3 && os.Args[1] == "--reference" {
		book, err := zip.OpenReader(os.Args[2])
		if err != nil {
			log.Fatal(err)
		}
		err = reference(&book.Reader, os.Stdout)
		book.Close()
		if err != nil {
			log.Fatal(err)
		}
		return
	}
	if len(os.Args) != 9 {
		log.Fatal("usage: fixture output-dir card-copy member book regular italic bold bold-italic")
	}
	if err := prepare(os.Args[1], os.Args[2], os.Args[3], os.Args[4:]); err != nil {
		log.Fatal(err)
	}
}

func validName(s string) bool {
	return fs.ValidPath(s) && s != "." && len(s) < 256 && !strings.ContainsAny(s, "\\\":?*") &&
		strings.IndexFunc(s, func(r rune) bool { return r < 32 || r > 126 }) == -1
}

func prepare(out, root, member string, files []string) error {
	if member == "@book" {
		member = ""
	} else if !validName(member) {
		return errMember
	}
	source, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer source.Close()
	var h strings.Builder
	fmt.Fprintf(&h, "constexpr char chapter[] = %q;\nconstexpr Input files[] = {\n", member)
	remaining := int64(4 << 20)
	var passage string
	for i, name := range files {
		if !validName(name) {
			return fmt.Errorf("%w %q", errPath, name)
		}
		f, err := source.Open(name)
		if err != nil {
			return err
		}
		defer f.Close()
		sum := crc32.NewIEEE()
		size, err := io.Copy(sum, io.LimitReader(f, remaining+1))
		if err != nil {
			return err
		}
		if size == 0 || size > remaining {
			return errSize
		}
		remaining -= size
		fmt.Fprintf(&h, "  {%q, %d, 0x%08x},\n", "/"+name, size, sum.Sum32())
		if i == 0 {
			book, err := zip.NewReader(f, size)
			if err != nil {
				return err
			}
			if member == "" {
				continue
			}
			chapter, err := book.Open(member)
			if err != nil {
				return err
			}
			defer chapter.Close()
			limit := &io.LimitedReader{R: chapter, N: 128*1024 + 1}
			passage, err = paragraphs(limit)
			if limit.N == 0 {
				return errChapterSize
			}
			if err != nil {
				return err
			}
		}
	}
	h.WriteString("};\n")
	dest, err := os.OpenRoot(out)
	if err != nil {
		return err
	}
	defer dest.Close()
	if err := dest.WriteFile("passage.txt", []byte(passage), 0600); err != nil {
		return err
	}
	return dest.WriteFile("main/fixture.h", []byte(h.String()), 0600)
}

func paragraphs(r io.Reader) (string, error) {
	dec := xml.NewDecoder(r)
	var lines []string
	var p strings.Builder
	active := false
	for {
		token, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", err
		}
		switch item := token.(type) {
		case xml.StartElement:
			if item.Name.Local == "p" {
				active = true
			}
			if active && (item.Name.Local == "em" || item.Name.Local == "i") {
				p.WriteByte('*')
			}
		case xml.EndElement:
			if active && (item.Name.Local == "em" || item.Name.Local == "i") {
				p.WriteByte('*')
			}
			if item.Name.Local == "p" {
				lines = append(lines, strings.Join(strings.Fields(p.String()), " "))
				p.Reset()
				active = false
			}
		case xml.CharData:
			if active {
				if strings.ContainsRune(string(item), '*') {
					return "", errStar
				}
				p.Write(item)
			}
		}
	}
	if len(lines) == 0 {
		return "", errEmpty
	}
	return strings.Join(lines, "\n"), nil
}

// List the original files in deterministic order, omitting .DS_Store.
// Check every file against the backup before the first write on the device.
func inventory(dir string) (string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	var result strings.Builder
	err = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || entry.Name() == ".DS_Store" {
			return nil
		}
		if !entry.Type().IsRegular() || !validName(name) {
			return fmt.Errorf("%w %q", errPath, name)
		}
		f, err := root.Open(name)
		if err != nil {
			return err
		}
		defer f.Close()
		h := crc32.NewIEEE()
		size, err := io.Copy(h, f)
		if err != nil {
			return err
		}
		if size > 1<<32-1 {
			return errSize
		}
		fmt.Fprintf(&result, "{%q, %d, 0x%08x},\n", "/"+name, size, h.Sum32())
		return nil
	})
	return result.String(), err
}
