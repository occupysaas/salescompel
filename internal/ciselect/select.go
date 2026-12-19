package ciselect

import (
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
)

type Selection struct {
	Full                   bool
	GoPackages, Groups     []string
	CoreRegex              map[string]string
	SkipGo, SkipPlaywright string
	Reasons                []Reason
}
type Reason struct{ Path, Selected string }
type Inputs struct {
	FullReason string
	CoreTests  map[string][]string
	Quarantine []Entry
}
type set map[string]bool

func (s set) sorted() []string { return slices.Sorted(maps.Keys(s)) }
func expression(names []string, exact bool) string {
	if len(names) == 0 {
		return ""
	}
	terms := make([]string, 0, len(names))
	for _, name := range names {
		terms = append(terms, regexp.QuoteMeta(name))
	}
	pattern := "(" + strings.Join(terms, "|") + ")"
	if exact {
		return "^" + pattern + "$"
	}
	return pattern
}
func Select(changed []string, graph map[string][]string, base Inputs) (Selection, error) {
	s := Selection{GoPackages: []string{}, Groups: []string{}, CoreRegex: map[string]string{}, Reasons: []Reason{}}
	for pkg, names := range base.CoreTests {
		s.CoreRegex[pkg] = expression(names, true)
	}
	var goTests, browserTests []string
	for _, e := range base.Quarantine {
		if e.Kind == "go" {
			goTests = append(goTests, e.Name)
		} else {
			browserTests = append(browserTests, e.Name)
		}
	}
	s.SkipGo = expression(goTests, true)
	s.SkipPlaywright = expression(browserTests, false)
	if base.FullReason != "" {
		s.Full = true
		s.Reasons = append(s.Reasons, Reason{base.FullReason, "full"})
	}
	reverse := map[string][]string{}
	for pkg, imports := range graph {
		for _, dep := range imports {
			reverse[dep] = append(reverse[dep], pkg)
		}
	}
	groups, packages := set{}, set{}
	server := closure(serverPackage, graph)
	for _, name := range changed {
		if docsOnly(name) {
			s.Reasons = append(s.Reasons, Reason{name, "docs only"})
			continue
		}
		selected := set{}
		for _, rule := range rules {
			for _, pattern := range strings.Fields(rule.patterns) {
				if matches(pattern, name) {
					for _, g := range strings.Fields(rule.groups) {
						selected[g] = true
					}
					break
				}
			}
		}
		pkg := owner(name, graph)
		if selected["full"] || (pkg == "" && (strings.HasSuffix(name, ".go") || len(selected) == 0)) {
			s.Full = true
			s.Reasons = append(s.Reasons, Reason{name, "full"})
			continue
		}
		if server[pkg] {
			// The built server serves the api, clients and browser suites.
			for _, g := range []string{"api", "clients", "browser"} {
				selected[g] = true
			}
		}
		for _, p := range affected(pkg, reverse) {
			packages[p] = true
			if p == "salescompel/internal/platform" {
				for _, g := range platformGroups {
					selected[g] = true
				}
			} else {
				selected["database"] = true
			}
			s.Reasons = append(s.Reasons, Reason{name, p})
		}
		for _, g := range selected.sorted() {
			groups[g] = true
			s.Reasons = append(s.Reasons, Reason{name, g})
		}
	}
	if s.Full {
		s.Groups = slices.Clone(allGroups)
	} else {
		s.Groups = append(s.Groups, groups.sorted()...)
		s.GoPackages = append(s.GoPackages, packages.sorted()...)
	}
	return s, nil
}
func owner(name string, graph map[string][]string) string {
	for dir := path.Dir(name); ; dir = path.Dir(dir) {
		pkg := path.Join("salescompel", dir)
		if _, ok := graph[pkg]; ok {
			return pkg
		}
		if dir == "." || dir == "/" || strings.HasSuffix(name, ".go") {
			return ""
		}
	}
}
func affected(pkg string, reverse map[string][]string) []string {
	if pkg == "" {
		return nil
	}
	seen := set{}
	queue := []string{pkg}
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		if seen[p] {
			continue
		}
		seen[p] = true
		queue = append(queue, reverse[p]...)
	}
	return seen.sorted()
}

const serverPackage = "salescompel/cmd/salescompel"

// closure returns root and everything it imports, directly or transitively.
func closure(root string, graph map[string][]string) set {
	seen := set{}
	if _, ok := graph[root]; !ok {
		return seen
	}
	queue := []string{root}
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		if !seen[p] {
			seen[p] = true
			queue = append(queue, graph[p]...)
		}
	}
	return seen
}
