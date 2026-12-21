package mdapi

import (
	"path"
	"strings"
)

// ContentPair is one content file and its -meta.xml file in a metadata
// folder such as classes/ or email/. FullName is the path below the folder
// without the content file's extension (F/T for email/F/T.email); Content
// and Meta are the two file names.
type ContentPair struct{ Dir, FullName, Content, Meta string }

// ContentPairs pairs each content file in one of dirs with the -meta.xml file
// beside it, in the order of names. A content file without its -meta.xml file,
// and a -meta.xml file without its content file, form no pair. used names both
// files of every pair. The dry run and the deploy pair files this way.
func ContentPairs(names []string, files map[string][]byte, dirs map[string]string) (pairs []ContentPair, used map[string]bool) {
	used = map[string]bool{}
	for _, name := range names {
		dir, rel, ok := strings.Cut(name, "/")
		if !ok {
			continue
		}
		if dirs[dir] == "" || strings.HasSuffix(name, "-meta.xml") {
			continue
		}
		if _, ok := files[name+"-meta.xml"]; !ok {
			continue
		}
		used[name], used[name+"-meta.xml"] = true, true
		full := strings.TrimSuffix(rel, path.Ext(rel))
		pairs = append(pairs, ContentPair{Dir: dir, FullName: full, Content: name, Meta: name + "-meta.xml"})
	}
	return pairs, used
}
