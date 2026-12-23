package main

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// change is one block of the input: a text in a file, and what to put in its place.
type change struct{ file, search, replace string }

func readChanges(in io.Reader) ([]change, error) {
	input, err := io.ReadAll(in)
	if err != nil {
		return nil, fmt.Errorf("standard input: %w", err)
	}
	var (
		changes []change
		file    string
		named   int // the line that names a file no block has followed yet
	)
	stray := func(line string) error {
		return fmt.Errorf("line %d: %q is neither a block nor the file of one", named, line)
	}
	lines := strings.Split(string(input), "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		switch {
		case line == "" || strings.HasPrefix(line, "#"):
		case !strings.HasPrefix(line, "<<<<<<<"):
			if named > 0 {
				return nil, stray(file)
			}
			file, named = line, i+1
		case file == "":
			return nil, fmt.Errorf("line %d: no file is named before this block", i+1)
		default:
			rest := lines[i+1:]
			end := slices.IndexFunc(rest, func(l string) bool { return strings.HasPrefix(l, ">>>>>>>") })
			if end < 0 {
				return nil, fmt.Errorf("line %d: this block has no >>>>>>> after it", i+1)
			}
			middle := slices.IndexFunc(rest[:end], func(l string) bool { return strings.TrimSpace(l) == "=======" })
			if middle < 0 {
				return nil, fmt.Errorf("line %d: this block has no ======= in it", i+1)
			}
			changes = append(changes, change{file, strings.Join(rest[:middle], "\n"), strings.Join(rest[middle+1:end], "\n")})
			named, i = 0, i+1+end
		}
	}
	if named > 0 {
		return nil, stray(file)
	}
	if len(changes) == 0 {
		return nil, errors.New("no changes on standard input")
	}
	return changes, nil
}

// edit is a change found in its file.
type edit struct {
	change
	path      string // as go spells it, since go ignores an overlay for any other spelling
	real      string // with every symlink resolved
	problem   string // why the change cannot be tried, if it cannot
	source    string
	changed   string
	from, to  int        // what differs, in source
	recording *recording // of the package the file is in, if it tells which tests reach the change
	at        int        // the number of the change's point in it
	attempts  int
}

func (e *edit) locate(source string) {
	switch n := strings.Count(source, e.search); {
	case e.search == "":
		e.problem = "SEARCH is empty"
		return
	case n == 0:
		e.problem = "SEARCH is not in the file"
		return
	case n > 1:
		e.problem = "SEARCH is on " + linesOf(source, e.search) + ": add the text around it"
		return
	}
	at := strings.Index(source, e.search)
	before, after := 0, 0
	for before < min(len(e.search), len(e.replace)) && e.search[before] == e.replace[before] {
		before++
	}
	for after < min(len(e.search), len(e.replace))-before && e.search[len(e.search)-1-after] == e.replace[len(e.replace)-1-after] {
		after++
	}
	e.source, e.changed = source, source[:at]+e.replace+source[at+len(e.search):]
	e.from, e.to = at+before, at+len(e.search)-after
	if e.search == e.replace {
		e.from, e.problem = at, "REPLACE is the same as SEARCH"
	}
}

func (e *edit) where() string {
	if e.source == "" {
		return e.file
	}
	return fmt.Sprintf("%s:%d", e.file, 1+strings.Count(e.source[:e.from], "\n"))
}

func linesOf(source, text string) string {
	var lines []string
	for at := 0; ; {
		next := strings.Index(source[at:], text)
		if next < 0 {
			break
		}
		lines = append(lines, strconv.Itoa(1+strings.Count(source[:at+next], "\n")))
		at += next + len(text)
	}
	if lines = slices.Compact(lines); len(lines) == 1 {
		return "line " + lines[0] + " more than once"
	}
	last := len(lines) - 1
	return "lines " + strings.Join(lines[:last], ", ") + " and " + lines[last]
}

// insertion puts text into a source in place of the cut bytes from at on.
type insertion struct {
	at, cut int
	text    string
}

func insert(source string, all []insertion) string {
	slices.SortStableFunc(all, func(a, b insertion) int { return a.at - b.at })
	var out strings.Builder
	at := 0
	for _, i := range all {
		out.WriteString(source[at:i.at])
		out.WriteString(i.text)
		at = i.at + i.cut
	}
	out.WriteString(source[at:])
	return out.String()
}

// statement is one that another can go before. Its point is where the recorder goes: at the
// statement itself, or at an earlier one that the program does not get past without reaching it.
type statement struct{ start, end, point int }

// codeBlock is a list of statements, whose braces are at from and to.
type codeBlock struct {
	from, to   int
	statements []statement
}

// blocksOf reads the blocks of a file, an outer one before those in it. A file with a goto has
// none, since a goto enters a block past its points.
func blocksOf(path, source string) []codeBlock {
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, path, source, parser.SkipObjectResolution)
	if err != nil {
		return nil
	}
	offset := func(p token.Pos) int { return files.File(file.Pos()).Offset(p) }
	var out []codeBlock
	clauses := map[*ast.BlockStmt]bool{}
	jumps := false
	ast.Inspect(file, func(n ast.Node) bool {
		var list []ast.Stmt
		var from, to token.Pos
		switch n := n.(type) {
		case *ast.SwitchStmt:
			clauses[n.Body] = true
		case *ast.TypeSwitchStmt:
			clauses[n.Body] = true
		case *ast.SelectStmt:
			clauses[n.Body] = true
		case *ast.BranchStmt:
			jumps = jumps || n.Tok == token.GOTO
		case *ast.BlockStmt:
			if !clauses[n] {
				list, from, to = n.List, n.Lbrace+1, n.Rbrace
			}
		case *ast.CaseClause:
			list, from, to = n.Body, n.Colon+1, n.End()
		case *ast.CommClause:
			list, from, to = n.Body, n.Colon+1, n.End()
		}
		if !from.IsValid() || !to.IsValid() {
			return true
		}
		b := codeBlock{from: offset(from), to: offset(to)}
		for i, s := range list {
			start := offset(s.Pos())
			point := start
			if i > 0 && !leaves(list[i-1]) {
				point = b.statements[i-1].point
			}
			b.statements = append(b.statements, statement{start, offset(s.End()), point})
		}
		out = append(out, b)
		return true
	})
	if jumps {
		return nil
	}
	return out
}

// leaves tells whether the statement after this one may be passed by.
func leaves(s ast.Stmt) bool {
	switch s.(type) {
	case *ast.AssignStmt, *ast.DeclStmt, *ast.DeferStmt, *ast.EmptyStmt, *ast.ExprStmt, *ast.GoStmt, *ast.IncDecStmt, *ast.SendStmt:
		return false
	}
	return true
}

func pointsOf(blocks []codeBlock) []int {
	var out []int
	for _, b := range blocks {
		if len(b.statements) == 0 {
			out = append(out, b.from)
		}
		for _, s := range b.statements {
			out = append(out, s.point)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// point finds where the code goes before it can run what the edit changes.
func (e *edit) point(blocks []codeBlock) (int, bool) {
	found, ok := 0, false
	for _, b := range blocks {
		if e.from < b.from || e.to > b.to {
			continue
		}
		found, ok = b.from, true
		for _, s := range b.statements {
			found = s.point
			if s.end >= e.from {
				break
			}
		}
	}
	return found, ok
}

var (
	unusedVariable = regexp.MustCompile(`^declared and not used: (\w+)$`)
	unusedImport   = regexp.MustCompile(`^"[^"]+" imported (as \w+ )?and not used$`)
)

// buildError is what the compiler says about a place in the changed file.
type buildError struct {
	line, column int
	text         string
}

// useUnused lets a change build that takes the last use of a variable or an import away.
func (e *edit) useUnused(errs []buildError) bool {
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, e.path, e.changed, parser.SkipObjectResolution)
	if err != nil {
		return false
	}
	offset := func(p token.Pos) int { return files.Position(p).Offset }
	var all []insertion
	for _, problem := range errs {
		if problem.line > files.File(file.Pos()).LineCount() {
			continue
		}
		at := files.File(file.Pos()).LineStart(problem.line) + token.Pos(problem.column-1)
		if m := unusedVariable.FindStringSubmatch(problem.text); m != nil {
			if after, separator := scopeOf(file, at); after.IsValid() {
				all = append(all, insertion{at: offset(after), text: separator + " _ = " + m[1] + ";"})
			}
		} else if unusedImport.MatchString(problem.text) {
			for _, spec := range file.Imports {
				if spec.Pos() == at {
					all = append(all, insertion{at: offset(at), cut: offset(spec.Path.Pos()) - offset(at), text: "_ "})
				}
			}
		}
	}
	e.changed = insert(e.changed, all)
	return len(all) > 0
}

// scopeOf finds where the variable declared at a position can first be used.
func scopeOf(file *ast.File, declared token.Pos) (at token.Pos, separator string) {
	var around []ast.Node
	ast.Inspect(file, func(n ast.Node) bool {
		if n == nil || declared < n.Pos() || declared >= n.End() {
			return false
		}
		around = append(around, n)
		return true
	})
	for i := len(around) - 1; i > 0; i-- {
		switch n := around[i].(type) {
		case *ast.RangeStmt:
			return n.Body.Lbrace + 1, ""
		case *ast.AssignStmt, *ast.DeclStmt:
			switch parent := around[i-1].(type) {
			case *ast.IfStmt:
				return parent.Body.Lbrace + 1, ""
			case *ast.ForStmt:
				return parent.Body.Lbrace + 1, ""
			case *ast.SwitchStmt:
				return firstClause(parent.Body), ""
			case *ast.TypeSwitchStmt:
				return firstClause(parent.Body), ""
			case *ast.CommClause:
				if parent.Comm == n {
					return parent.Colon + 1, ""
				}
			}
			return n.End(), ";"
		}
	}
	return token.NoPos, ""
}

func firstClause(body *ast.BlockStmt) token.Pos {
	if len(body.List) > 0 {
		if clause, ok := body.List[0].(*ast.CaseClause); ok {
			return clause.Colon + 1
		}
	}
	return token.NoPos
}
