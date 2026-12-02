package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"salescompel/internal/platform"
)

func layoutCommand(ctx context.Context, s *platform.Store, args []string, out io.Writer) error {
	if len(args) < 2 {
		return errors.New("usage: salescompel layout list|show|set|assign|delete")
	}
	fs := flag.NewFlagSet("layout", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	tenant := fs.String("tenant", "", "tenant")
	object := fs.String("object", "", "object API name")
	name := fs.String("name", "", "layout name")
	profile := fs.String("profile", "", "profile name")
	file := fs.String("file", "", "layout JSON file")
	if e := fs.Parse(args[2:]); e != nil || fs.NArg() != 0 {
		return errors.New("invalid layout flags")
	}
	if *tenant == "" {
		return errors.New("tenant required")
	}
	if args[1] != "list" && (*object == "" || *name == "") {
		return errors.New("object and name required")
	}
	switch args[1] {
	case "list":
		layouts, e := s.Layouts(ctx, *tenant, *object)
		if e != nil {
			return e
		}
		for _, v := range layouts {
			if _, e = fmt.Fprintf(out, "%s\t%s\t%s\t%s\n", v.ID, v.Object, v.Name, strings.Join(v.Profiles, ", ")); e != nil {
				return e
			}
		}
		return nil
	case "show":
		body, e := s.ShowLayout(ctx, *tenant, *object, *name)
		if e != nil {
			return e
		}
		_, e = out.Write(body)
		return e
	case "set":
		if *file == "" {
			return errors.New("file required")
		}
		body, e := os.ReadFile(*file)
		if e != nil {
			return e
		}
		id, e := s.SetLayout(ctx, *tenant, *object, *name, body)
		if e != nil {
			return e
		}
		_, e = fmt.Fprintln(out, id)
		return e
	case "assign":
		if *profile == "" {
			return errors.New("profile required")
		}
		return s.AssignLayout(ctx, *tenant, *object, *profile, *name)
	case "delete":
		return s.DeleteLayout(ctx, *tenant, *object, *name)
	}
	return errors.New("unknown layout command")
}
