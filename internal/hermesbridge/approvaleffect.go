package hermesbridge

import (
	"fmt"
	"path"
	"slices"
	"strings"
	"unicode"
)

// approvalWhy is the card's "asked because" line, from the first classification Hermes gave.
func approvalWhy(kinds []string, desc string) string {
	if len(kinds) == 0 && desc != "" {
		kinds = []string{desc}
	}
	if len(kinds) == 0 {
		return ""
	}
	if k, ok := kindKo[kinds[0]]; ok {
		return k.does + " 명령이라 물어봐요"
	}
	return "위험할 수 있는 명령이라 물어봐요"
}

// clause is one thing the command does, as it reads mid-sentence ("…지우고") and at the end ("…지워요").
type clause struct{ and, end string }

// deleteKinds are Hermes classifications whose danger is a delete; the effect line must then name a delete.
var deleteKinds = map[string]bool{
	"recursive delete": true, "recursive delete (long flag)": true, "recursive delete (flags after operands)": true,
	"find -delete": true, "find -exec/-execdir rm": true, "xargs with rm": true,
	"git clean with force (deletes untracked files)": true,
}

// scriptRunners take a script as an argument; their words are not read for hosts or screen calls.
var scriptRunners = map[string]bool{"python": true, "python3": true, "node": true, "ruby": true, "perl": true, "bash": true,
	"sh": true, "zsh": true, "osascript": true, "deno": true, "bun": true, "php": true}

// approvalEffect says in one line what the command does, read only from what the shell words show: rm and find -delete
// targets, files written with > or >>, the folder cd moves to, internet hosts, and calls to the Kyeot screen API.
// Empty when nothing is read, when a target hides a command ($(…), backticks, process substitution), or when a
// classification Hermes gave is one the line would not cover: a line naming only the harmless part would mislead.
func approvalEffect(kinds []string, desc, command string) string {
	if len(kinds) == 0 && desc != "" {
		kinds = []string{desc}
	}
	var where string
	cds := 0
	var deletes, writes []clause
	var files, words []string
	hidden := false
	for _, c := range shellCommands(command) {
		hidden = hidden || c.hidden
		for _, f := range c.writes {
			if f != "" && !strings.HasPrefix(f, "/dev/") && !slices.Contains(files, fileName(f)) {
				files = append(files, fileName(f))
			}
		}
		args := commandWords(c.words)
		if len(args) == 0 {
			continue
		}
		for _, a := range args[1:] {
			hidden = hidden || hidesCommand(a)
		}
		name := path.Base(args[0])
		if !scriptRunners[name] {
			words = append(words, args...)
		} else if len(kinds) == 0 { // nothing to check the line against, and the script is unread
			hidden = true
		}
		switch name {
		case "cd":
			cds++
			if len(deletes) == 0 && len(files) == 0 && len(args) > 1 {
				where = folderName(args[1])
			} else {
				cds++ // a cd after something was done: one folder would not hold for all of it
			}
		case "rm":
			deletes = append(deletes, rmClause(args[1:])...)
		case "find":
			if cl, ok := findClause(args[1:]); ok {
				deletes = append(deletes, cl)
			}
		}
	}
	if hidden || slices.ContainsFunc(files, hidesCommand) {
		return ""
	}
	for _, k := range kinds {
		switch {
		case deleteKinds[k] && len(deletes) > 0:
		case k == "overwrite project env/config via redirection" && len(files) > 0:
		default:
			return ""
		}
	}
	if cds > 1 {
		where = ""
	}
	if len(files) > 0 {
		n := names(files)
		writes = append(writes, clause{n + " 파일에 쓰고", n + " 파일에 써요"})
	}
	acts := append(deletes, writes...)
	all := strings.Join(words, " ")
	for _, d := range deckCalls {
		if strings.Contains(all, ":7701"+d.path) {
			acts = append(acts, clause{d.and, d.text})
		}
	}
	var hosts []string
	for _, m := range remoteHost.FindAllStringSubmatch(all, -1) {
		if h := m[1]; h != "127.0.0.1" && h != "localhost" && !slices.Contains(hosts, h) {
			hosts = append(hosts, h)
		}
	}
	if len(hosts) > 0 {
		n := names(hosts)
		acts = append(acts, clause{n + "에 접속하고", n + "에 접속해요"})
	}
	acts = slices.CompactFunc(acts, func(a, b clause) bool { return a == b })
	if len(acts) == 0 {
		return ""
	}
	if len(acts) > 3 {
		more := fmt.Sprintf("그 밖에 %d가지 일을 더 해요", len(acts)-2)
		acts = append(acts[:2], clause{end: more})
	}
	var b strings.Builder
	if where != "" {
		b.WriteString(where + " 폴더에서 ")
	}
	for i, a := range acts {
		if i == len(acts)-1 {
			b.WriteString(a.end)
		} else {
			b.WriteString(a.and + " ")
		}
	}
	return clip(b.String(), 120)
}

func hidesCommand(w string) bool { return strings.Contains(w, "$(") || strings.Contains(w, "`") }

// wideNames are delete targets too wide for a name: the whole home, root or current folder.
var wideNames = map[string]string{
	"~": "홈", "~/*": "홈", "$HOME": "홈", "$HOME/*": "홈", "${HOME}": "홈", "${HOME}/*": "홈",
	"/": "루트", "/*": "루트",
	".": "지금", "./*": "지금", "*": "지금",
}

// wideTarget names the folder a delete target covers whole, or "" for an ordinary target.
func wideTarget(p string) string {
	if p != "/" {
		p = strings.TrimRight(p, "/")
	}
	if p == "" {
		p = "/"
	}
	return wideNames[p]
}

// wideClause says how much a delete covers: everything (folders too) or every file, in the home, root or current folder.
func wideClause(where string, recursive bool) clause {
	what := where + " 폴더 안의 모든 파일을"
	switch {
	case where == "루트" && recursive:
		what = "루트 폴더 전체를"
	case recursive:
		what = where + " 폴더 안의 모든 것을"
	}
	return clause{what + " 지우고", what + " 지워요"}
}

func rmClause(args []string) []clause {
	recursive := false
	var targets, wide []string
	opts := true
	for _, a := range args {
		switch {
		case opts && a == "--":
			opts = false
		case opts && strings.HasPrefix(a, "--"):
			recursive = recursive || a == "--recursive"
		case opts && strings.HasPrefix(a, "-") && len(a) > 1:
			recursive = recursive || strings.ContainsAny(a, "rR")
		case wideTarget(a) != "":
			if w := wideTarget(a); !slices.Contains(wide, w) {
				wide = append(wide, w)
			}
		default:
			targets = append(targets, fileName(a))
		}
	}
	var out []clause
	for _, w := range wide {
		out = append(out, wideClause(w, recursive))
	}
	if len(targets) == 0 {
		return out
	}
	n := names(targets)
	if recursive {
		return append(out, clause{n + " 폴더를 폴더째 지우고", n + " 폴더를 폴더째 지워요"})
	}
	return append(out, clause{n + " 파일을 지우고", n + " 파일을 지워요"})
}

// findClause reads find … -delete (or -exec rm). With no test besides the folder, it deletes everything under it.
func findClause(args []string) (clause, bool) {
	deletes := slices.Contains(args, "-delete")
	pattern, dir := "", ""
	var starts []string
	for len(starts) < len(args) && !strings.HasPrefix(args[len(starts)], "-") && args[len(starts)] != "!" && args[len(starts)] != "(" {
		starts = append(starts, args[len(starts)])
	}
	if len(starts) > 0 && starts[0] != "." {
		dir = folderName(starts[0])
	}
	tests := false
	for i := len(starts); i < len(args); i++ {
		a := args[i]
		switch {
		case (a == "-exec" || a == "-execdir") && i+1 < len(args) && path.Base(args[i+1]) == "rm":
			deletes = true
			for i < len(args) && args[i] != ";" && args[i] != "+" {
				i++
			}
		case a == "-delete" || a == "-depth":
		case (a == "-name" || a == "-iname") && i+1 < len(args) && pattern == "":
			pattern = fileName(args[i+1])
			tests = true
			i++
		default:
			tests = true
		}
	}
	if !deletes {
		return clause{}, false
	}
	if len(starts) == 0 {
		starts = []string{"."}
	}
	for _, st := range starts {
		if w := wideTarget(st); w != "" && !tests {
			return wideClause(w, true), true
		}
	}
	what := "찾은 파일을"
	if pattern != "" {
		what = pattern + " 파일을"
	}
	if dir != "" {
		what = dir + " 폴더의 " + what
	}
	return clause{what + " 지우고", what + " 지워요"}, true
}

// fileName is the last part of a path; a "*.ext" pattern reads as its extension. A last part that says nothing alone
// (".", "*", "/", a glob) keeps the whole path.
func fileName(p string) string {
	b := path.Base(strings.TrimRight(p, "/"))
	switch {
	case strings.HasPrefix(b, "*.") && len(b) > 2 && !strings.ContainsAny(b[2:], "*?[/"):
		return b[2:]
	case b == "." || b == ".." || b == "/" || b == "" || strings.ContainsAny(b, "*?["):
		return p
	}
	return b
}

func folderName(p string) string {
	switch strings.TrimRight(p, "/") {
	case "~", "$HOME":
		return "홈"
	case ".", "":
		return ""
	}
	return fileName(p)
}

func names(xs []string) string {
	if len(xs) > 2 {
		return fmt.Sprintf("%s 외 %d개", xs[0], len(xs)-1)
	}
	return strings.Join(xs, ", ")
}

// commandWords drops what runs before the real command: VAR=value, sudo, env and the like.
func commandWords(words []string) []string {
	for len(words) > 0 {
		w := words[0]
		if i := strings.IndexByte(w, '='); i > 0 && !strings.ContainsAny(w[:i], "/-") {
			words = words[1:]
			continue
		}
		switch w {
		case "sudo", "env", "command", "nohup", "time", "exec":
			words = words[1:]
			for len(words) > 0 && strings.HasPrefix(words[0], "-") { // sudo -u root, env -i
				if f := words[0]; len(words) > 1 && (f == "-u" || f == "-g" || f == "-h" || f == "-p" || f == "-C" || f == "-D") {
					words = words[1:]
				}
				words = words[1:]
			}
			continue
		}
		return words
	}
	return nil
}

type shellCmd struct {
	words  []string
	writes []string // targets of > and >>
	hidden bool     // process substitution: a command inside a word position
}

// shellCommands splits a command line into simple commands as plain shell reading goes: quotes join words, $(…) and
// backticks stay inside one word, comments and heredoc bodies are skipped, and redirect targets are set apart.
func shellCommands(s string) []shellCmd {
	r := []rune(s)
	var cmds []shellCmd
	var cur shellCmd
	var word strings.Builder
	inWord := false
	next := "" // what the next word is: "write", "skip" (input file, fd), "heredoc"
	heredocs := []string{}
	flush := func() {
		if !inWord {
			return
		}
		w := word.String()
		word.Reset()
		inWord = false
		switch next {
		case "write":
			cur.writes = append(cur.writes, w)
		case "heredoc":
			heredocs = append(heredocs, w)
		case "skip":
		default:
			cur.words = append(cur.words, w)
		}
		next = ""
	}
	end := func() {
		flush()
		if len(cur.words) > 0 || len(cur.writes) > 0 || cur.hidden {
			cmds = append(cmds, cur)
		}
		cur = shellCmd{}
		next = ""
	}
	at := func(i int) rune {
		if i < len(r) {
			return r[i]
		}
		return 0
	}
	for i := 0; i < len(r); i++ {
		c := r[i]
		switch {
		case c == '\'':
			j := i + 1
			for j < len(r) && r[j] != '\'' {
				j++
			}
			word.WriteString(string(r[i+1 : min(j, len(r))]))
			inWord, i = true, j
		case c == '"':
			j := i + 1
			for j < len(r) && r[j] != '"' {
				if r[j] == '\\' {
					j++
				}
				j++
			}
			word.WriteString(string(r[i+1 : min(j, len(r))]))
			inWord, i = true, j
		case c == '\\':
			if at(i+1) != '\n' && at(i+1) != 0 {
				word.WriteRune(r[i+1])
				inWord = true
			}
			i++
		case c == '$' && at(i+1) == '(':
			j, depth := i+1, 0
			for ; j < len(r); j++ {
				if r[j] == '(' {
					depth++
				} else if r[j] == ')' {
					if depth--; depth == 0 {
						break
					}
				}
			}
			word.WriteString(string(r[i:min(j+1, len(r))]))
			inWord, i = true, j
		case c == '`':
			j := i + 1
			for j < len(r) && r[j] != '`' {
				j++
			}
			word.WriteString(string(r[i:min(j+1, len(r))]))
			inWord, i = true, j
		case c == '#' && !inWord:
			for i+1 < len(r) && r[i+1] != '\n' {
				i++
			}
		case c == '\n':
			end()
			for _, delim := range heredocs { // skip each body up to its closing line
				for i+1 < len(r) {
					j := i + 1
					for j < len(r) && r[j] != '\n' {
						j++
					}
					line := strings.TrimSpace(string(r[i+1 : j]))
					i = j
					if line == delim {
						break
					}
				}
			}
			heredocs = heredocs[:0]
		case (c == '<' || c == '>') && at(i+1) == '(':
			cur.hidden = true
			end()
		case c == '>' || (c == '&' && at(i+1) == '>'):
			if inWord && strings.Trim(word.String(), "0123456789") == "" { // 2>file: the digits are a descriptor
				word.Reset()
				inWord = false
			}
			flush()
			if c == '&' {
				i++
			}
			if at(i+1) == '>' {
				i++
			}
			if at(i+1) == '&' { // >&2 joins descriptors
				i++
				next = "skip"
			} else if at(i+1) == '|' {
				i++
				next = "write"
			} else {
				next = "write"
			}
		case c == '<':
			flush()
			switch {
			case at(i+1) == '<' && at(i+2) == '<':
				i += 2
				next = "skip"
			case at(i+1) == '<':
				i++
				if at(i+1) == '-' {
					i++
				}
				next = "heredoc"
			default:
				next = "skip"
			}
		case c == ';' || c == '|' || c == '&' || c == '(' || c == ')':
			end()
		case unicode.IsSpace(c):
			flush()
		default:
			word.WriteRune(c)
			inWord = true
		}
	}
	end()
	return cmds
}
