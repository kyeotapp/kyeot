package scripts

import (
	"bufio"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// A test that waits for something to happen must use testlimit.Wait (decktest.WaitLimit), not its own short limit:
// a 2-second limit that passes on a laptop fails on a loaded CI machine. A literal limit is allowed only for a wait
// where nothing must happen, marked with "// quiet" on the same line.
var literalWait = []*regexp.Regexp{
	regexp.MustCompile(`case <-time\.After\(\d`),
	regexp.MustCompile(`context\.WithTimeout\([^,]+, \d`),
	regexp.MustCompile(`(deadline|end) :?= time\.Now\(\)\.Add\(\d`),
}

func TestWaitsUseTheSharedLimit(t *testing.T) {
	var bad []string
	scanned := 0
	for _, root := range []string{"../internal", "../cmd"} {
		err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, "_test.go") {
				return err
			}
			scanned++
			f, err := os.Open(path)
			if err != nil {
				return err
			}
			defer f.Close()
			sc := bufio.NewScanner(f)
			sc.Buffer(nil, 1<<20)
			for n := 1; sc.Scan(); n++ {
				line := sc.Text()
				if strings.Contains(line, "// quiet") {
					continue
				}
				for _, re := range literalWait {
					if re.MatchString(line) {
						bad = append(bad, path+":"+strconv.Itoa(n)+": "+strings.TrimSpace(line))
						break
					}
				}
			}
			return sc.Err()
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if scanned == 0 {
		t.Fatal("no test files found")
	}
	if len(bad) > 0 {
		t.Fatalf("waits with their own limit; use testlimit.Wait, or mark a wait where nothing must happen with // quiet:\n%s", strings.Join(bad, "\n"))
	}
}
