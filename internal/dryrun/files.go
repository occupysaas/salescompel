package dryrun

import (
	"fmt"
	"strings"

	"salescompel/internal/bundle"
)

// fileObjects are the objects whose rows refer to binaries, with the folder
// an export keeps them in.
var fileObjects = []struct{ object, folder string }{{"Attachment", "Attachments/"}, {"ContentVersion", "ContentVersion/"}}

// ClassifyFiles matches Attachment and ContentVersion rows with the binaries
// in the input. It reports counts and the first five record numbers only.
func ClassifyFiles(in *bundle.Input) []Item {
	var items []Item
	used := map[string]bool{}
	complete := true
	for _, fo := range fileObjects {
		o := findObject(in, fo.object)
		if o == nil {
			continue
		}
		header, _ := o.Header()
		keyName := "Id"
		if in.Kind == bundle.KindBundle {
			keyName = fileShaColumn
		}
		keyCol, urlCol := -1, -1
		for i, h := range header {
			switch {
			case strings.EqualFold(h, keyName):
				keyCol = i
			case strings.EqualFold(h, "ContentUrl"):
				urlCol = i
			}
		}
		var present, missing int
		var lines []int
		problems, _ := o.Rows(func(n int, rec []string) error {
			key := ""
			if keyCol >= 0 && keyCol < len(rec) && rec[keyCol] != "" {
				key = rec[keyCol]
				if in.Kind != bundle.KindBundle {
					key = fo.folder + key
				}
			}
			if key == "" && fo.object == "ContentVersion" && urlCol >= 0 && urlCol < len(rec) && rec[urlCol] != "" {
				return nil // a link: no binary is expected
			}
			if _, ok := in.Binaries[key]; ok && key != "" {
				present++
				used[key] = true
				return nil
			}
			missing++
			if len(lines) < maxLines {
				lines = append(lines, n)
			}
			return nil
		})
		if keyCol < 0 {
			complete = false
		}
		if len(problems) > 0 {
			complete = false
			continue
		}
		path := o.Parts[0].Path
		if present > 0 {
			items = append(items, Item{Area: "file", Type: fo.object, Name: o.Name, Path: path, Classification: Supported, Severity: Info,
				Rows: &present, Message: "The binary for each of these rows is in the input."})
		}
		if missing > 0 {
			items = append(items, Item{Area: "file", Type: fo.object, Name: o.Name, Path: path, Classification: Inaccessible, Severity: Blocker,
				Code: "file-missing", Rows: &missing, Lines: lines, Message: fmt.Sprintf("%d rows refer to a binary that is not in the input.", missing)})
		}
	}
	if !complete {
		return items
	}
	orphans := 0
	for key := range in.Binaries {
		if !used[key] {
			orphans++
		}
	}
	if orphans > 0 {
		items = append(items, Item{Area: "file", Type: "Binary", Name: "binaries", Classification: Inaccessible, Severity: Warning,
			Code: "file-orphan", Rows: &orphans, Message: fmt.Sprintf("%d binary files have no row that refers to them.", orphans)})
	}
	return items
}

func findObject(in *bundle.Input, name string) *bundle.ObjectFile {
	for n, o := range in.Objects {
		if strings.EqualFold(n, name) && len(o.Parts) > 0 {
			return o
		}
	}
	return nil
}
