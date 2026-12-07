package mdapi

import "fmt"

type Package struct {
	Version string        `xml:"version"`
	Types   []PackageType `xml:"types"`
}

type PackageType struct {
	Name    string   `xml:"name"`
	Members []string `xml:"members"`
}

func ParsePackage(data []byte) (Package, error) {
	n, e := ParseTree("package.xml", data)
	if e != nil {
		return Package{}, e
	}
	if n.Name != "Package" {
		return Package{}, fmt.Errorf("expected Package root")
	}
	p := Package{Version: n.Value("version")}
	for _, c := range n.Children {
		if c.Name != "types" {
			continue
		}
		t := PackageType{Name: c.Value("name")}
		for _, m := range c.Children {
			if m.Name == "members" {
				t.Members = append(t.Members, m.Text)
			}
		}
		p.Types = append(p.Types, t)
	}
	return p, nil
}

func (p Package) Marshal() []byte {
	n := &Node{Name: "Package"}
	for _, t := range p.Types {
		c := &Node{Name: "types"}
		for _, m := range t.Members {
			c.Children = append(c.Children, &Node{Name: "members", Text: m})
		}
		c.Children = append(c.Children, &Node{Name: "name", Text: t.Name})
		n.Children = append(n.Children, c)
	}
	n.Children = append(n.Children, &Node{Name: "version", Text: p.Version})
	return n.Marshal()
}
