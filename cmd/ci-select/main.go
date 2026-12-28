package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"salescompel/internal/ciselect"
)

func main() {
	git := func(args ...string) ([]byte, error) { return exec.Command("git", args...).Output() }
	if err := run(os.Args[1:], git, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, git func(...string) ([]byte, error), out io.Writer) error {
	flags := flag.NewFlagSet("ci-select", flag.ContinueOnError)
	base := flags.String("base", "origin/main", "base revision")
	full := flags.Bool("label-full", false, "select the full suite")
	if err := flags.Parse(args); err != nil {
		return err
	}
	inputs, err := readInputs()
	if err != nil {
		return err
	}
	var changed []string
	var graph map[string][]string
	switch {
	case *full:
		inputs.FullReason = "full-ci"
	default:
		if _, err := git("merge-base", "--", *base, "HEAD"); err != nil {
			inputs.FullReason = "no merge base"
			break
		}
		diff, err := git("diff", "--name-only", "--no-renames", "-z", "--end-of-options", *base+"...HEAD", "--")
		if err != nil {
			return fmt.Errorf("git diff: %w", err)
		}
		if len(diff) > 0 {
			changed = strings.Split(strings.TrimSuffix(string(diff), "\x00"), "\x00")
		}
		graph, err = packageGraph()
		if err != nil {
			return err
		}
	}
	s, err := ciselect.Select(changed, graph, inputs)
	if err != nil {
		return err
	}
	if file := os.Getenv("GITHUB_STEP_SUMMARY"); file != "" {
		if err := writeSummary(file, s.Reasons); err != nil {
			return err
		}
		// The selection becomes a job output, and a job's outputs are limited
		// to 1 MiB, which the reasons of a large change exceed.
		s.Reasons = nil
	}
	return json.NewEncoder(out).Encode(s)
}

func readInputs() (ciselect.Inputs, error) {
	in := ciselect.Inputs{CoreTests: map[string][]string{}}
	data, err := os.ReadFile("ci/core-tests.txt")
	if err != nil {
		return in, err
	}
	for i, line := range strings.Split(string(data), "\n") {
		line, _, _ = strings.Cut(line, "#")
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if len(fields) != 2 {
			return in, fmt.Errorf("ci/core-tests.txt:%d: expected package and test name", i+1)
		}
		in.CoreTests[fields[0]] = append(in.CoreTests[fields[0]], fields[1])
	}
	data, err = os.ReadFile("ci/go-test-times.json")
	if err != nil {
		return in, err
	}
	var times struct {
		Shards int
		Tests  map[string]float64
	}
	if err := json.Unmarshal(data, &times); err != nil {
		return in, fmt.Errorf("ci/go-test-times.json: %w", err)
	}
	if times.Shards < 1 || len(times.Tests) == 0 {
		return in, errors.New("ci/go-test-times.json: expected shards and tests")
	}
	in.Shards, in.Times = times.Shards, times.Tests
	data, err = os.ReadFile("ci/quarantine.txt")
	if err != nil {
		return in, err
	}
	in.Quarantine, err = ciselect.ParseQuarantine(bytes.NewReader(data), time.Now().UTC())
	return in, err
}

func packageGraph() (map[string][]string, error) {
	cmd := exec.Command("go", "list", "-deps", "-test", "-json", "./...")
	cmd.Stderr = os.Stderr
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	graph, err := decodeGraph(pipe)
	pipe.Close()
	waitErr := cmd.Wait()
	return graph, errors.Join(err, waitErr)
}

func decodeGraph(r io.Reader) (map[string][]string, error) {
	graph := map[string][]string{}
	dec := json.NewDecoder(r)
	for {
		var p struct {
			ImportPath                         string
			Imports, TestImports, XTestImports []string
			ForTest                            string
		}
		err := dec.Decode(&p)
		if err == io.EOF {
			return graph, nil
		}
		if err != nil {
			return nil, err
		}
		pkg := basePackage(p.ImportPath)
		if p.ForTest != "" && pkg == p.ForTest+"_test" {
			pkg = p.ForTest
		}
		if !strings.HasPrefix(pkg, "salescompel") {
			continue
		}
		deps := graph[pkg]
		for _, imports := range [][]string{p.Imports, p.TestImports, p.XTestImports} {
			for _, imp := range imports {
				dep := basePackage(imp)
				// The synthetic test binary imports the external test package.
				if strings.HasSuffix(p.ImportPath, ".test") && dep == pkg+"_test" {
					continue
				}
				if dep != pkg && strings.HasPrefix(dep, "salescompel") {
					deps = append(deps, dep)
				}
			}
		}
		graph[pkg] = deps
	}
}
func basePackage(name string) string {
	base, _, _ := strings.Cut(name, " [")
	return strings.TrimSuffix(base, ".test")
}

func writeSummary(file string, reasons []ciselect.Reason) error {
	f, err := os.OpenFile(file, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0666)
	if err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("| Changed path | Selected |\n| --- | --- |\n")
	escape := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "|", "&#124;", "\r", "&#13;", "\n", "&#10;", "`", "&#96;")
	for _, r := range reasons {
		fmt.Fprintf(&b, "| %s | %s |\n", escape.Replace(r.Path), escape.Replace(r.Selected))
	}
	_, err = io.WriteString(f, b.String())
	return errors.Join(err, f.Close())
}
