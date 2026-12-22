package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The made-up project the screenshots show: "lumen", a small static site generator. Everything
// here is invented: the people, the code, the dates. Nothing comes from a real repository.

type person struct{ name, email string }

var (
	ada       = person{"Ada Lovelace", "ada@example.com"}
	grace     = person{"Grace Hopper", "grace@example.com"}
	alan      = person{"Alan Turing", "alan@example.com"}
	margaret  = person{"Margaret Hamilton", "margaret@example.com"}
	katherine = person{"Katherine Johnson", "katherine@example.com"}
	edsger    = person{"Edsger Dijkstra", "edsger@example.com"}
)

type demo struct {
	t   *testing.T
	dir string
}

// git runs git in the demo repository as who, at the date (RFC 3339, UTC).
func (d *demo) git(who person, date string, args ...string) string {
	d.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = d.dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME="+who.name, "GIT_AUTHOR_EMAIL="+who.email,
		"GIT_COMMITTER_NAME="+who.name, "GIT_COMMITTER_EMAIL="+who.email,
		"GIT_AUTHOR_DATE="+date, "GIT_COMMITTER_DATE="+date,
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		d.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (d *demo) write(path, content string) {
	d.t.Helper()
	p := filepath.Join(d.dir, path)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		d.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		d.t.Fatal(err)
	}
}

func (d *demo) read(path string) string {
	d.t.Helper()
	b, err := os.ReadFile(filepath.Join(d.dir, path))
	if err != nil {
		d.t.Fatal(err)
	}
	return string(b)
}

// edit replaces the one place old occurs in the file.
func (d *demo) edit(path, old, new string) {
	d.t.Helper()
	s := d.read(path)
	if strings.Count(s, old) != 1 {
		d.t.Fatalf("%s: %q occurs %d times", path, old, strings.Count(s, old))
	}
	d.write(path, strings.Replace(s, old, new, 1))
}

func (d *demo) commit(who person, date, msg string) {
	d.t.Helper()
	d.git(who, date, "add", "-A")
	d.git(who, date, "commit", "-q", "-m", msg)
}

// demoRepo builds lumen's history in a temp folder named "lumen" and leaves a dirty work tree:
// staged, unstaged and untracked changes. main is checked out, three commits ahead of origin/main.
func demoRepo(t *testing.T) string {
	t.Helper()
	d := &demo{t: t, dir: filepath.Join(t.TempDir(), "lumen")}
	if err := os.MkdirAll(d.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	d.git(ada, "2026-02-02T09:00:00Z", "init", "-q", "-b", "main")

	d.write("go.mod", "module example.com/lumen\n\ngo 1.22\n")
	d.write("README.md", "# lumen\n\nA small static site generator: Markdown in, HTML out.\n")
	d.write("cmd/lumen/main.go", mainV1)
	d.commit(ada, "2026-02-02T09:00:00Z", "Start the project")

	d.write("site/config.go", configGo)
	d.edit("cmd/lumen/main.go", mainV1Usage, mainV2Config)
	d.edit("cmd/lumen/main.go", "import (\n\t\"fmt\"\n\t\"os\"\n)", "import (\n\t\"fmt\"\n\t\"os\"\n\n\t\"example.com/lumen/site\"\n)")
	d.commit(ada, "2026-02-03T14:20:00Z", "Read lumen.toml\n\nMissing keys keep their defaults; an unknown key is an error with its line number, so a typo doesn't pass silently.")

	d.write("site/markdown.go", markdownV1)
	d.write("site/build.go", buildV1)
	d.edit("cmd/lumen/main.go", "\tfmt.Println(\"building\", cfg.Title)\n", "\tif err := site.Build(dir, cfg); err != nil {\n\t\tfmt.Fprintln(os.Stderr, \"lumen:\", err)\n\t\tos.Exit(1)\n\t}\n")
	d.commit(grace, "2026-02-05T11:05:00Z", "Render Markdown pages to HTML")
	d.git(ada, "2026-02-05T12:00:00Z", "tag", "-a", "v0.1.0", "-m", "lumen 0.1.0")

	d.write("site/templates/page.html", pageHTML)
	d.edit("site/build.go", "import (\n\t\"fmt\"\n", "import (\n\t\"fmt\"\n\t\"html/template\"\n")
	d.edit("site/build.go", "[]byte(Markdown(string(data)))", "renderPage(cfg, rel, Markdown(string(data)))")
	d.write("site/build.go", d.read("site/build.go")+buildRenderPage)
	d.edit("site/markdown.go", "\tsc := bufio.NewScanner(strings.NewReader(src))\n", "\tinCode := false\n\tsc := bufio.NewScanner(strings.NewReader(src))\n")
	d.edit("site/markdown.go", "\t\tswitch {\n\t\tcase strings.TrimSpace(line) == \"\":", markdownFence)
	d.commit(grace, "2026-02-09T16:40:00Z", "Add page templates and fenced code blocks")

	// feature/themes, merged below
	d.git(alan, "2026-02-11T09:30:00Z", "checkout", "-q", "-b", "feature/themes")
	d.write("site/theme.go", themeGo)
	d.commit(alan, "2026-02-11T09:30:00Z", "Add a theme loader")
	d.write("site/themes/default.css", "body { font: 16px/1.6 system-ui, sans-serif; max-width: 42rem; margin: 3rem auto; color: #222; }\n")
	d.write("site/themes/dark.css", "body { font: 16px/1.6 system-ui, sans-serif; max-width: 42rem; margin: 3rem auto; color: #ddd; background: #111; }\n")
	d.write("site/theme.go", d.read("site/theme.go")+themesFunc)
	d.edit("site/theme.go", "\t\"io/fs\"\n", "\t\"io/fs\"\n\t\"strings\"\n")
	d.commit(alan, "2026-02-12T14:20:00Z", "Ship the default and dark themes")

	d.git(margaret, "2026-02-12T16:05:00Z", "checkout", "-q", "main")
	d.edit("site/build.go", "fmt.Println(\"  \", rel)", "fmt.Println(\"  \", filepath.ToSlash(rel))")
	d.edit("site/build.go", "strings.TrimSuffix(rel, \".md\")+\".html\")", "filepath.FromSlash(strings.TrimSuffix(filepath.ToSlash(rel), \".md\")+\".html\"))")
	d.commit(margaret, "2026-02-12T16:05:00Z", "Fix page paths on Windows")

	d.git(ada, "2026-02-13T10:00:00Z", "merge", "-q", "--no-ff", "-m", "Merge branch 'feature/themes'", "feature/themes")
	d.git(ada, "2026-02-13T10:30:00Z", "tag", "-a", "v0.2.0", "-m", "lumen 0.2.0")
	d.git(ada, "2026-02-13T10:30:00Z", "branch", "release/0.2")

	d.write("site/build.go", buildV8)
	d.commit(ada, "2026-02-16T13:45:00Z", "Build pages in parallel\n\nOne goroutine per CPU renders the pages; the first error wins and the rest of the pages are still written.")

	// origin is as of now; the commits below are not pushed
	bare := filepath.Join(t.TempDir(), "origin.git")
	d.git(ada, "2026-02-16T13:46:00Z", "clone", "-q", "--bare", d.dir, bare)
	d.git(ada, "2026-02-16T13:46:00Z", "remote", "add", "origin", bare)
	d.git(ada, "2026-02-16T13:46:00Z", "fetch", "-q", "origin")
	d.git(ada, "2026-02-16T13:46:00Z", "branch", "-q", "--set-upstream-to=origin/main", "main")

	d.write("site/watch.go", watchGo)
	d.edit("cmd/lumen/main.go", "\tif err := site.Build(dir, cfg); err != nil {", "\tif len(os.Args) > 1 && os.Args[1] == \"--watch\" {\n\t\tsite.Watch(dir, cfg)\n\t\treturn\n\t}\n\tif err := site.Build(dir, cfg); err != nil {")
	d.commit(katherine, "2026-03-02T10:10:00Z", "Add a --watch flag that rebuilds when a page changes")

	d.git(edsger, "2026-03-10T15:00:00Z", "checkout", "-q", "-b", "feature/search")
	d.write("site/search.go", searchGo)
	d.commit(edsger, "2026-03-10T15:00:00Z", "Index the text of every page for search")
	d.edit("site/search.go", "// Index maps a word to the pages it appears on.", "// Index maps a word to the pages it appears on. Words are lower case.")
	d.write("site/search.go", d.read("site/search.go")+searchWrite)
	d.edit("site/search.go", "import (\n\t\"regexp\"", "import (\n\t\"encoding/json\"\n\t\"os\"\n\t\"regexp\"")
	d.commit(edsger, "2026-03-12T17:30:00Z", "Write search.json next to the pages")
	d.git(edsger, "2026-03-12T17:31:00Z", "push", "-q", "origin", "feature/search")
	d.git(edsger, "2026-03-12T17:31:00Z", "checkout", "-q", "main")

	d.edit("site/markdown.go", "out.WriteString(line + \"\\n\")", "out.WriteString(html.EscapeString(line) + \"\\n\")")
	d.write("site/markdown_test.go", markdownTest)
	d.commit(grace, "2026-03-19T17:40:00Z", "Escape HTML inside code blocks\n\nA page that showed <script> in a fenced block used to run it.")

	// the newest commit, the one the overview shows: several files, a body
	d.write("site/links.go", linksGo)
	d.write("site/links_test.go", linksTest)
	d.write("docs/usage.md", usageMD)
	d.edit("site/build.go", "// Page is one source file on its way to becoming a page.\ntype Page struct {\n\tSource string // path of the .md file\n\tRel    string // path relative to the source folder, with slashes\n\tDest   string // path of the .html file to write\n}", "// Page is one source file on its way to becoming a page.\ntype Page struct {\n\tSource string // path of the .md file\n\tRel    string // path relative to the source folder, with slashes\n\tDest   string // path of the .html file to write\n\tHTML   string // the rendered body, for the link check\n}")
	d.edit("site/build.go", "\twork := make(chan Page)", "\twork := make(chan *Page)")
	d.edit("site/build.go", "\tfor _, p := range pages {\n\t\twork <- p\n\t}", "\tfor i := range pages {\n\t\twork <- &pages[i]\n\t}")
	d.edit("site/build.go", "func renderFile(cfg *Config, p Page) error {", "func renderFile(cfg *Config, p *Page) error {")
	d.edit("site/build.go", "\tbody := Markdown(string(data))\n", "\tbody := Markdown(string(data))\n\tp.HTML = body\n")
	d.edit("site/build.go", "\twg.Wait()\n\treturn first\n}", "\twg.Wait()\n\tif first != nil {\n\t\treturn first\n\t}\n\treturn checkLinks(pages)\n}")
	d.edit("cmd/lumen/main.go", "\t\tfmt.Fprintln(os.Stderr, \"lumen:\", err)\n\t\tos.Exit(1)\n\t}\n}", "\t\tfmt.Fprintln(os.Stderr, \"lumen:\", err)\n\t\tos.Exit(2)\n\t}\n}")
	d.commit(ada, "2026-03-20T09:15:00Z", "Report every broken link at the end of a build\n\nThe build used to stop at the first page that failed. It now renders all of them, then checks the relative links between pages and lists every one that points nowhere, with the page it is on.\n\nExit code 2 means the pages were written but some links are broken.")

	// the work tree: staged, unstaged and untracked changes
	d.edit("README.md", "Markdown in, HTML out.\n", "Markdown in, HTML out.\n\n## Usage\n\nRun lumen in a folder with a lumen.toml; see docs/usage.md.\n")
	d.write("docs/changelog.md", "# Changelog\n\n## Unreleased\n\n- Broken links are reported at the end of a build.\n- Search index (feature/search, not merged yet).\n")
	d.edit("site/theme.go", "return nil, fmt.Errorf(\"unknown theme %q\", name)", "return nil, fmt.Errorf(\"unknown theme %q (have %s)\", name, strings.Join(Themes(), \", \"))")
	d.git(ada, "2026-03-20T10:00:00Z", "add", "README.md", "docs/changelog.md", "site/theme.go")
	d.edit("README.md", "see docs/usage.md.\n", "see docs/usage.md.\nPages that link to a page that doesn't exist fail the build.\n")
	d.edit("site/markdown.go", "\tvar para []string\n", "\tvar para []string\n\tinList := false\n")
	d.edit("site/markdown.go", "\tflush := func() {\n", "\tflush := func() {\n\t\tif inList {\n\t\t\tout.WriteString(\"</ul>\\n\")\n\t\t\tinList = false\n\t\t}\n")
	d.edit("site/markdown.go", "\t\tdefault:\n\t\t\tpara = append", "\t\tcase strings.HasPrefix(line, \"- \"):\n\t\t\tflush()\n\t\t\tif !inList {\n\t\t\t\tout.WriteString(\"<ul>\\n\")\n\t\t\t\tinList = true\n\t\t\t}\n\t\t\tfmt.Fprintf(&out, \"<li>%s</li>\\n\", html.EscapeString(line[2:]))\n\t\tdefault:\n\t\t\tpara = append")
	d.edit("site/markdown.go", "\t\tcase strings.HasPrefix(line, \"## \"):", "\t\tcase strings.HasPrefix(line, \"### \"):\n\t\t\tflush()\n\t\t\tfmt.Fprintf(&out, \"<h3>%s</h3>\\n\", html.EscapeString(line[4:]))\n\t\tcase strings.HasPrefix(line, \"## \"):")
	d.edit("site/build.go", "// Build renders every .md file under cfg.Source into cfg.Output, one goroutine per CPU.", "// Build renders every .md file under cfg.Source into cfg.Output, one goroutine per CPU, and\n// then checks the links between the pages.")
	d.write("notes/ideas.txt", "- tags pages\n- RSS feed\n- minify the CSS\n")
	d.write("site/templates/post.html", "<article>\n  <h1>{{ .Title }}</h1>\n  <time>{{ .Date }}</time>\n{{ .Body }}\n</article>\n")
	return d.dir
}

const mainV1Usage = "\tfmt.Println(\"usage: lumen [--version] [dir]\")\n"

const mainV1 = `package main

import (
	"fmt"
	"os"
)

const version = "0.1.0-dev"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--version" {
		fmt.Println("lumen", version)
		return
	}
	fmt.Println("usage: lumen [--version] [dir]")
}
`

const mainV2Config = `	dir := "."
	if len(os.Args) > 1 {
		dir = os.Args[len(os.Args)-1]
	}
	cfg, err := site.Load(dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "lumen:", err)
		os.Exit(1)
	}
	fmt.Println("building", cfg.Title)
`

const configGo = `package site

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Config is read from lumen.toml in the site's root folder.
type Config struct {
	Title   string
	BaseURL string
	Source  string
	Output  string
	Theme   string
}

// Load reads lumen.toml from dir. Missing keys keep their defaults.
func Load(dir string) (*Config, error) {
	cfg := &Config{Title: "Untitled", Source: "content", Output: "public", Theme: "default"}
	data, err := os.ReadFile(filepath.Join(dir, "lumen.toml"))
	if os.IsNotExist(err) {
		return cfg, nil
	}
	if err != nil {
		return nil, err
	}
	for n, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("lumen.toml:%d: expected key = value", n+1)
		}
		val = strings.Trim(strings.TrimSpace(val), "\"")
		switch strings.TrimSpace(key) {
		case "title":
			cfg.Title = val
		case "base_url":
			cfg.BaseURL = strings.TrimRight(val, "/")
		case "source":
			cfg.Source = val
		case "output":
			cfg.Output = val
		case "theme":
			cfg.Theme = val
		default:
			return nil, fmt.Errorf("lumen.toml:%d: unknown key %q", n+1, strings.TrimSpace(key))
		}
	}
	return cfg, nil
}
`

const markdownV1 = `package site

import (
	"bufio"
	"fmt"
	"html"
	"strings"
)

// Markdown turns a small subset of Markdown into HTML: headings and paragraphs.
func Markdown(src string) string {
	var out strings.Builder
	var para []string
	flush := func() {
		if len(para) > 0 {
			fmt.Fprintf(&out, "<p>%s</p>\n", html.EscapeString(strings.Join(para, " ")))
			para = nil
		}
	}
	sc := bufio.NewScanner(strings.NewReader(src))
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.TrimSpace(line) == "":
			flush()
		case strings.HasPrefix(line, "# "):
			flush()
			fmt.Fprintf(&out, "<h1>%s</h1>\n", html.EscapeString(line[2:]))
		case strings.HasPrefix(line, "## "):
			flush()
			fmt.Fprintf(&out, "<h2>%s</h2>\n", html.EscapeString(line[3:]))
		default:
			para = append(para, strings.TrimSpace(line))
		}
	}
	flush()
	return out.String()
}
`

const markdownFence = `		switch {
		case strings.HasPrefix(line, "~~~"):
			flush()
			inCode = !inCode
			if inCode {
				out.WriteString("<pre><code>")
			} else {
				out.WriteString("</code></pre>\n")
			}
		case inCode:
			out.WriteString(line + "\n")
		case strings.TrimSpace(line) == "":`

const buildV1 = `package site

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Build renders every .md file under cfg.Source into cfg.Output.
func Build(root string, cfg *Config) error {
	src := filepath.Join(root, cfg.Source)
	out := filepath.Join(root, cfg.Output)
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(path, ".md") {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		dest := filepath.Join(out, strings.TrimSuffix(rel, ".md")+".html")
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		fmt.Println("  ", rel)
		return os.WriteFile(dest, []byte(Markdown(string(data))), 0o644)
	})
}
`

const buildRenderPage = `
var pageTemplate = template.Must(template.ParseFiles("site/templates/page.html"))

// renderPage puts a page's HTML body into the page template.
func renderPage(cfg *Config, rel, body string) []byte {
	var b strings.Builder
	err := pageTemplate.Execute(&b, map[string]any{
		"Title":   strings.TrimSuffix(rel, ".md") + " · " + cfg.Title,
		"BaseURL": cfg.BaseURL,
		"Body":    template.HTML(body),
	})
	if err != nil {
		return []byte(err.Error())
	}
	return []byte(b.String())
}
`

const pageHTML = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <title>{{ .Title }}</title>
  <link rel="stylesheet" href="{{ .BaseURL }}/theme.css">
</head>
<body>
  <main>
{{ .Body }}
  </main>
</body>
</html>
`

const themeGo = `package site

import (
	"embed"
	"fmt"
	"io/fs"
)

//go:embed themes/*.css
var themes embed.FS

// ThemeCSS returns the stylesheet of a built-in theme.
func ThemeCSS(name string) ([]byte, error) {
	data, err := fs.ReadFile(themes, "themes/"+name+".css")
	if err != nil {
		return nil, fmt.Errorf("unknown theme %q", name)
	}
	return data, nil
}
`

const themesFunc = `
// Themes lists the names of the built-in themes.
func Themes() []string {
	entries, _ := fs.ReadDir(themes, "themes")
	var names []string
	for _, e := range entries {
		names = append(names, strings.TrimSuffix(e.Name(), ".css"))
	}
	return names
}
`

const buildV8 = `package site

import (
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// Page is one source file on its way to becoming a page.
type Page struct {
	Source string // path of the .md file
	Rel    string // path relative to the source folder, with slashes
	Dest   string // path of the .html file to write
}

// Build renders every .md file under cfg.Source into cfg.Output, one goroutine per CPU.
func Build(root string, cfg *Config) error {
	pages, err := findPages(root, cfg)
	if err != nil {
		return err
	}
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		first error
	)
	work := make(chan Page)
	for i := 0; i < runtime.NumCPU(); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for p := range work {
				if err := renderFile(cfg, p); err != nil {
					mu.Lock()
					if first == nil {
						first = fmt.Errorf("%s: %w", p.Rel, err)
					}
					mu.Unlock()
				}
			}
		}()
	}
	for _, p := range pages {
		work <- p
	}
	close(work)
	wg.Wait()
	return first
}

// findPages lists the .md files under the source folder.
func findPages(root string, cfg *Config) ([]Page, error) {
	src := filepath.Join(root, cfg.Source)
	out := filepath.Join(root, cfg.Output)
	var pages []Page
	err := filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(path, ".md") {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		rel = filepath.ToSlash(rel)
		pages = append(pages, Page{
			Source: path,
			Rel:    rel,
			Dest:   filepath.Join(out, filepath.FromSlash(strings.TrimSuffix(rel, ".md")+".html")),
		})
		return nil
	})
	return pages, err
}

// renderFile reads one page, renders it and writes the result.
func renderFile(cfg *Config, p Page) error {
	data, err := os.ReadFile(p.Source)
	if err != nil {
		return err
	}
	body := Markdown(string(data))
	if err := os.MkdirAll(filepath.Dir(p.Dest), 0o755); err != nil {
		return err
	}
	fmt.Println("  ", p.Rel)
	return os.WriteFile(p.Dest, renderPage(cfg, p.Rel, body), 0o644)
}

var pageTemplate = template.Must(template.ParseFiles("site/templates/page.html"))

// renderPage puts a page's HTML body into the page template.
func renderPage(cfg *Config, rel, body string) []byte {
	var b strings.Builder
	err := pageTemplate.Execute(&b, map[string]any{
		"Title":   strings.TrimSuffix(rel, ".md") + " · " + cfg.Title,
		"BaseURL": cfg.BaseURL,
		"Body":    template.HTML(body),
	})
	if err != nil {
		return []byte(err.Error())
	}
	return []byte(b.String())
}
`

const watchGo = `package site

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Watch rebuilds the site whenever a page's size or time changes, until the process is stopped.
func Watch(root string, cfg *Config) {
	var last string
	for {
		pages, err := findPages(root, cfg)
		if err == nil {
			var stamp string
			for _, p := range pages {
				if info, err := os.Stat(p.Source); err == nil {
					stamp += fmt.Sprintf("%s:%d:%d;", filepath.Base(p.Source), info.Size(), info.ModTime().UnixNano())
				}
			}
			if stamp != last {
				last = stamp
				if err := Build(root, cfg); err != nil {
					fmt.Fprintln(os.Stderr, "lumen:", err)
				}
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
}
`

const searchGo = `package site

import (
	"regexp"
	"strings"
)

var word = regexp.MustCompile("[a-z0-9]{3,}")

// Index maps a word to the pages it appears on.
type Index map[string][]string

// Add records the words of a page's text.
func (ix Index) Add(page, text string) {
	seen := map[string]bool{}
	for _, w := range word.FindAllString(strings.ToLower(text), -1) {
		if !seen[w] {
			seen[w] = true
			ix[w] = append(ix[w], page)
		}
	}
}
`

const searchWrite = `
// Write saves the index as JSON, for the search box in the page template.
func (ix Index) Write(path string) error {
	data, err := json.MarshalIndent(ix, "", " ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}
`

const markdownTest = `package site

import "testing"

func TestCodeBlockIsEscaped(t *testing.T) {
	got := Markdown("~~~\n<script>alert(1)</script>\n~~~\n")
	want := "<pre><code>&lt;script&gt;alert(1)&lt;/script&gt;\n</code></pre>\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
`

const linksGo = `package site

import (
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
)

var href = regexp.MustCompile("href=\"([^\"#]+)[^\"]*\"")

// checkLinks looks at every relative link in the rendered pages and reports the ones that point
// at a page that doesn't exist, all of them at once.
func checkLinks(pages []Page) error {
	known := map[string]bool{}
	for _, p := range pages {
		known[strings.TrimSuffix(p.Rel, ".md")+".html"] = true
	}
	var broken []string
	for _, p := range pages {
		for _, m := range href.FindAllStringSubmatch(p.HTML, -1) {
			target := m[1]
			if strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") {
				continue
			}
			if !known[path.Join(path.Dir(p.Rel), target)] {
				broken = append(broken, fmt.Sprintf("%s: %s", p.Rel, target))
			}
		}
	}
	if len(broken) == 0 {
		return nil
	}
	sort.Strings(broken)
	return fmt.Errorf("%d broken links:\n  %s", len(broken), strings.Join(broken, "\n  "))
}
`

const linksTest = `package site

import (
	"strings"
	"testing"
)

func TestCheckLinksListsEveryBrokenLink(t *testing.T) {
	pages := []Page{
		{Rel: "index.md", HTML: "<a href=\"about.html\">About</a> <a href=\"gone.html\">x</a>"},
		{Rel: "about.md", HTML: "<a href=\"index.html#top\">Home</a> <a href=\"https://example.com/\">e</a> <a href=\"nope.html\">x</a>"},
	}
	err := checkLinks(pages)
	if err == nil {
		t.Fatal("no error")
	}
	for _, want := range []string{"2 broken links", "index.md: gone.html", "about.md: nope.html"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("no %q in %q", want, err)
		}
	}
}
`

const usageMD = `# Using lumen

Put your pages in content/ as Markdown files and run lumen in the folder that holds
lumen.toml:

~~~
$ lumen
   index.md
   about.md
   guide/install.md
~~~

The pages are written to public/, one HTML file per page, with the same folder layout.

## Configuration

~~~
title = "My site"
base_url = "https://example.com"
theme = "dark"
~~~

Every key is optional. An unknown key is an error.

## Exit codes

- 0: the site was built
- 1: lumen could not read its configuration or a page
- 2: the pages were written, but some links between them are broken
`
