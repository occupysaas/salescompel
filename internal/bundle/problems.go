package bundle

type Problem struct {
	Code    string
	Path    string
	Message string
	Rows    []int
}

func (in *Input) problem(code, name, reason string) {
	in.Problems = append(in.Problems, Problem{Code: code, Path: name, Message: name + ": " + reason})
}
