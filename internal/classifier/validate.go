package classifier

import (
	"fmt"
	"maps"
	"strings"
)

// KnownNode is a node of the same source already stored in the database.
type KnownNode struct {
	Level     int
	PathCodes []string
}

// ValidateOptions configures Validate.
type ValidateOptions struct {
	// Known are nodes of this source already in external_categories (allowed as parents in partial imports).
	Known map[string]KnownNode
	// MaxDepth limits tree depth (root = level 0). Default 32.
	MaxDepth int
}

// Validate cleans the nodes and checks codes, names, duplicates, parents and cycles.
// It returns accepted nodes ordered parents-first with Level, PathCodes and IsLeaf computed.
// A rejected node rejects its whole subtree (PARENT_REJECTED); nothing is guessed or repaired silently.
func Validate(in []Node, opt ValidateOptions) ([]Node, Issues) {
	if opt.MaxDepth <= 0 {
		opt.MaxDepth = 32
	}
	var issues Issues
	add := func(s Severity, code, ext string, line int, format string, args ...any) {
		issues = append(issues, Issue{Severity: s, Code: code, ExternalCode: ext, Line: line, Message: fmt.Sprintf(format, args...)})
	}

	// 1. cleanup, names, duplicate codes
	byCode := make(map[string]*Node, len(in))
	order := make([]string, 0, len(in))
	for _, n := range in {
		n.Code = strings.TrimSpace(n.Code)
		n.ParentCode = strings.TrimSpace(n.ParentCode)
		names := make(map[string]string, len(n.Names))
		for l, v := range n.Names {
			l = strings.ToLower(strings.TrimSpace(l))
			v = strings.Join(strings.Fields(v), " ")
			if v == "" {
				continue
			}
			if !IsLocale(l) {
				add(Warning, IssueUnknownLocale, n.Code, n.Line, "locale %q is not supported (ru, kk, en); name ignored", l)
				continue
			}
			names[l] = v
		}
		n.Names = names
		if n.Code == "" {
			add(Error, IssueEmptyCode, "", n.Line, "category without code (name %q)", n.Name())
			continue
		}
		if len(n.Names) == 0 {
			add(Error, IssueNameMissing, n.Code, n.Line, "category %q has no name in ru/kk/en", n.Code)
			continue
		}
		if n.Names["ru"] == "" {
			add(Warning, IssueNameRuMissing, n.Code, n.Line, "category %q has no Russian name", n.Code)
		}
		if prev, ok := byCode[n.Code]; ok {
			if prev.ParentCode == n.ParentCode && maps.Equal(prev.Names, n.Names) {
				add(Warning, IssueDuplicateIdentical, n.Code, n.Line, "duplicate of line %d ignored", prev.Line)
			} else {
				add(Error, IssueDuplicateCode, n.Code, n.Line,
					"code %q already used at line %d with different parent or names; second record rejected", n.Code, prev.Line)
			}
			continue
		}
		nn := n
		byCode[n.Code] = &nn
		order = append(order, n.Code)
	}

	// 2. parents
	rejected := map[string]bool{}
	for _, code := range order {
		n := byCode[code]
		if n.ParentCode == "" {
			continue
		}
		if n.ParentCode == n.Code {
			add(Error, IssueSelfParent, n.Code, n.Line, "category %q is its own parent", n.Code)
			rejected[code] = true
			continue
		}
		if _, ok := byCode[n.ParentCode]; !ok {
			if _, known := opt.Known[n.ParentCode]; !known {
				add(Error, IssueParentNotFound, n.Code, n.Line, "parent %q of %q not found in source", n.ParentCode, n.Code)
				rejected[code] = true
			}
		}
	}

	// 3. cycles (iterative colouring along parent pointers)
	const (
		white = iota
		grey
		black
	)
	color := map[string]int{}
	for _, start := range order {
		if color[start] != white {
			continue
		}
		var stack []string
		cur := start
		for {
			n, ok := byCode[cur]
			if !ok || rejected[cur] || color[cur] == black {
				break
			}
			if color[cur] == grey { // cycle: from cur to end of stack
				i := len(stack) - 1
				for stack[i] != cur {
					i--
				}
				cyc := stack[i:]
				for _, c := range cyc {
					rejected[c] = true
					add(Error, IssueCycle, c, byCode[c].Line, "cycle in parent links: %s → %s", strings.Join(cyc, " → "), cur)
				}
				break
			}
			color[cur] = grey
			stack = append(stack, cur)
			if n.ParentCode == "" {
				break
			}
			cur = n.ParentCode
		}
		for _, c := range stack {
			color[c] = black
		}
	}

	// 4. levels and paths; propagate rejection to descendants
	type state struct {
		done bool
		ok   bool
	}
	st := map[string]*state{}
	var resolve func(code string) bool
	resolve = func(code string) bool {
		if s, ok := st[code]; ok && s.done {
			return s.ok
		}
		n := byCode[code]
		s := &state{done: true}
		st[code] = s
		switch {
		case rejected[code]:
		case n.ParentCode == "":
			n.Level, n.PathCodes, s.ok = 0, []string{code}, true
		default:
			if p, ok := byCode[n.ParentCode]; ok {
				// cycles are already rejected, so the recursion terminates
				if !resolve(p.Code) {
					add(Error, IssueParentRejected, code, n.Line, "parent %q was rejected", n.ParentCode)
					break
				}
				n.Level, n.PathCodes = p.Level+1, append(append([]string{}, p.PathCodes...), code)
			} else {
				k := opt.Known[n.ParentCode]
				n.Level, n.PathCodes = k.Level+1, append(append([]string{}, k.PathCodes...), code)
			}
			if n.Level > opt.MaxDepth {
				add(Error, IssueTooDeep, code, n.Line, "depth %d exceeds limit %d", n.Level, opt.MaxDepth)
				break
			}
			s.ok = true
		}
		if !s.ok {
			rejected[code] = true
		}
		return s.ok
	}
	for _, code := range order {
		resolve(code)
	}

	// 5. accepted nodes, leaf flags, sibling duplicates
	hasChild := map[string]bool{}
	var out []Node
	for _, code := range order {
		if !rejected[code] {
			n := byCode[code]
			hasChild[n.ParentCode] = true
			out = append(out, *n)
		}
	}
	siblings := map[string]string{}
	for i := range out {
		out[i].IsLeaf = !hasChild[out[i].Code]
		key := out[i].ParentCode + "\x00" + NormalizeTitle(out[i].Name())
		if first, dup := siblings[key]; dup {
			add(Warning, IssueDuplicateSibling, out[i].Code, out[i].Line,
				"same name %q as sibling %q under parent %q", out[i].Name(), first, out[i].ParentCode)
		} else {
			siblings[key] = out[i].Code
		}
	}
	SortByLevel(out)
	return out, issues
}
