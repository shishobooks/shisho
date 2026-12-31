package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"strings"
	"unicode"
)

var errBook = errors.New("unsupported EPUB for the card trial")

func readXML(book *zip.Reader, name string) ([]byte, error) {
	f, err := book.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 128*1024+1))
	if len(data) > 128*1024 {
		return nil, errChapterSize
	}
	return data, err
}

func link(base, href string) (string, error) {
	u, err := url.Parse(href)
	if err != nil || u.IsAbs() || u.Host != "" || u.Path == "" || strings.HasPrefix(u.Path, "/") {
		return "", errBook
	}
	name := path.Join(path.Dir(base), u.Path)
	if !validName(name) {
		return "", errBook
	}
	return name, nil
}

func contents(book *zip.Reader, name string) (map[string]bool, error) {
	data, err := readXML(book, name)
	if err != nil {
		return nil, err
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	targets := make(map[string]bool)
	for {
		token, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return targets, nil
		}
		if err != nil {
			return nil, err
		}
		if item, ok := token.(xml.StartElement); ok && item.Name.Local == "content" {
			for _, a := range item.Attr {
				if a.Name.Local == "src" {
					target, err := link(name, a.Value)
					if err != nil {
						return nil, err
					}
					targets[target] = true
				}
			}
		}
	}
}

// The independent host path follows the package and NCX with Go's ZIP
// and XML readers. Only the host checker receives the extracted text.
func reference(book *zip.Reader, out io.Writer) error {
	data, err := readXML(book, "META-INF/container.xml")
	if err != nil {
		return err
	}
	var container struct {
		Files []struct {
			Name string `xml:"full-path,attr"`
		} `xml:"rootfiles>rootfile"`
	}
	if err := xml.Unmarshal(data, &container); err != nil {
		return err
	}
	if len(container.Files) == 0 {
		return errBook
	}
	opf := container.Files[0].Name
	data, err = readXML(book, opf)
	if err != nil {
		return err
	}
	var pkg struct {
		Items []struct {
			ID   string `xml:"id,attr"`
			Href string `xml:"href,attr"`
		} `xml:"manifest>item"`
		Spine struct {
			TOC  string `xml:"toc,attr"`
			Refs []struct {
				ID string `xml:"idref,attr"`
			} `xml:"itemref"`
		} `xml:"spine"`
	}
	if err := xml.Unmarshal(data, &pkg); err != nil {
		return err
	}
	manifest := make(map[string]string)
	for _, item := range pkg.Items {
		name, err := link(opf, item.Href)
		if err != nil {
			return err
		}
		manifest[item.ID] = name
	}
	var targets map[string]bool
	if pkg.Spine.TOC != "" {
		targets, err = contents(book, manifest[pkg.Spine.TOC])
		if err != nil {
			return err
		}
	}
	if len(pkg.Spine.Refs) == 0 || len(pkg.Spine.Refs) > 512 {
		return errBook
	}
	var text []uint16
	var start, end uint32
	writeGroup := func() error {
		size := len(text)
		if size == 0 || size > 128*1024 {
			return errBook
		}
		header := [3]uint32{start, end, uint32(size)}
		if err := binary.Write(out, binary.LittleEndian, header); err != nil {
			return err
		}
		return binary.Write(out, binary.LittleEndian, text)
	}
	for _, ref := range pkg.Spine.Refs {
		name := manifest[ref.ID]
		if end > 0 && (targets == nil || targets[name]) {
			if err := writeGroup(); err != nil {
				return err
			}
			start, text = end, text[:0]
		}
		data, err := readXML(book, name)
		if err != nil {
			return err
		}
		part, err := styledText(bytes.NewReader(data))
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if len(part) > 0 && len(text) > 0 {
			text = append(text, '\n')
		}
		text = append(text, part...)
		end++
		if len(text) > 128*1024 {
			return errBook
		}
	}
	return writeGroup()
}

func styledText(r io.Reader) ([]uint16, error) {
	var text []uint16
	dec := xml.NewDecoder(r)
	active, italic, space, image := false, false, false, false
	line := func() {
		if len(text) > 0 {
			text = append(text, '\n')
		}
		space = false
	}
	for {
		token, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		switch item := token.(type) {
		case xml.StartElement:
			switch item.Name.Local {
			case "p", "h1", "h2", "h3", "h4", "h5", "h6":
				line()
				active = true
			case "em", "i":
				italic = active
			case "br":
				if active && len(text) > 0 && text[len(text)-1] != '\n' {
					line()
				}
			case "image", "img":
				image = true
			}
		case xml.EndElement:
			switch item.Name.Local {
			case "p", "h1", "h2", "h3", "h4", "h5", "h6":
				active = false
			case "em", "i":
				italic = false
			}
		case xml.CharData:
			if !active {
				continue
			}
			for _, r := range string(item) {
				if unicode.IsSpace(r) {
					space = len(text) > 0 && text[len(text)-1] != '\n'
					continue
				}
				if r >= 0x5800 {
					return nil, errBook
				}
				if space {
					text = append(text, ' ')
					space = false
				}
				if italic {
					r |= 0x8000
				}
				text = append(text, uint16(r))
			}
		}
	}
	for len(text) > 0 && text[len(text)-1] == '\n' {
		text = text[:len(text)-1]
	}
	if len(text) == 0 && image {
		return []uint16{'[', 'I', 'm', 'a', 'g', 'e', ']'}, nil
	}
	return text, nil
}
