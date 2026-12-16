// Command fake-grok is a deterministic offline Grok terminal provider fixture
// for INIT-05 (E27-T5) acceptance against real Mulgae builds.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"

	"golang.org/x/sys/unix"
)

type cfg struct {
	Mode         string `json:"mode"`
	EnteredFile  string `json:"entered_file"`
	ReleaseFile  string `json:"release_file"`
	FindingTitle string `json:"finding_title"`
	FindingCount int    `json:"finding_count"`
	ReportNote   string `json:"report_note"`
}

var (
	inputPaths   = regexp.MustCompile(`at (/\S+) (?:using|from).*? to (/\S+)`)
	noncePattern = regexp.MustCompile(`(?m)^MULGAE_COMPLETE:[0-9a-f]+$`)
)

func loadCfg() cfg {
	c := cfg{Mode: "success", FindingTitle: "E27-T5 logic state check", FindingCount: 1, ReportNote: "Verified E27-T5 report prose."}
	exe, err := os.Executable()
	if err != nil {
		return c
	}
	raw, err := os.ReadFile(exe + ".json")
	if err != nil {
		return c
	}
	_ = json.Unmarshal(raw, &c)
	if c.Mode == "" {
		c.Mode = "success"
	}
	if c.FindingTitle == "" {
		c.FindingTitle = "E27-T5 logic state check"
	}
	if c.FindingCount <= 0 {
		c.FindingCount = 1
	}
	if c.ReportNote == "" {
		c.ReportNote = "Verified E27-T5 report prose."
	}
	return c
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Println("grok 1.0.89 (abcdef123456)")
		return
	}
	c := loadCfg()
	fd := int(os.Stdin.Fd())
	term, err := unix.IoctlGetTermios(fd, unix.TIOCGETA)
	if err != nil {
		panic(err)
	}
	term.Lflag &^= unix.ICANON | unix.ECHO
	term.Cc[unix.VMIN], term.Cc[unix.VTIME] = 1, 0
	if err := unix.IoctlSetTermios(fd, unix.TIOCSETA, term); err != nil {
		panic(err)
	}
	fmt.Println("MULGAE_FIXTURE_IDLE")
	input := bufio.NewReader(os.Stdin)
	line, err := input.ReadString('\n')
	if err != nil {
		panic(err)
	}
	paths := inputPaths.FindStringSubmatch(line)
	if len(paths) != 3 {
		panic("fixture terminal launch missing prompt/output paths")
	}
	prompt, err := os.ReadFile(paths[1])
	if err != nil {
		panic(err)
	}
	fmt.Println("MULGAE_FIXTURE_WORKING")

	qualification := strings.HasSuffix(paths[2], "/probe.json")
	if qualification {
		if c.Mode == "login" {
			fmt.Println("auth.login_required")
			fmt.Println("MULGAE_FIXTURE_ERROR")
			_, _ = input.ReadString('\n')
			return
		}
		fields := map[string]string{}
		for _, ln := range strings.Split(string(prompt), "\n") {
			k, v, ok := strings.Cut(ln, "=")
			if ok && (k == "root" || k == "link" || k == "role") {
				fields[k] = v
			}
		}
		if len(fields) != 3 {
			panic("missing qualification challenge")
		}
		body, err := json.Marshal(struct {
			Root string `json:"root"`
			Link string `json:"link"`
			Role string `json:"role"`
		}{fields["root"], fields["link"], fields["role"]})
		if err != nil {
			panic(err)
		}
		if err := os.WriteFile(paths[2], append(body, '\n'), 0o600); err != nil {
			panic(err)
		}
		fmt.Println("MULGAE_FIXTURE_DONE")
		_, _ = input.ReadString('\n')
		return
	}

	isExtraction := strings.HasSuffix(paths[2], "/extraction.json")
	if !isExtraction && c.EnteredFile != "" && c.ReleaseFile != "" {
		fmt.Printf("E27_BARRIER %s %s\n", c.EnteredFile, c.ReleaseFile)
		_, _ = input.ReadString('\n')
	}

	findings := make([]any, 0, c.FindingCount)
	for i := 0; i < c.FindingCount; i++ {
		title := c.FindingTitle
		lineNum := 3
		quote := "const state = \"after\"\n"
		if c.FindingCount > 1 {
			title = fmt.Sprintf("%s #%03d", c.FindingTitle, i+1)
			lineNum = 4 + i
			quote = fmt.Sprintf("const line%03d = \"after-%03d\"\n", i+1, i+1)
		}
		findings = append(findings, map[string]any{
			"severity":    "low",
			"title":       title,
			"description": fmt.Sprintf("Deterministic finding %03d produced during E27-T5 acceptance.", i+1),
			"evidence": []any{
				map[string]any{
					"current": map[string]any{
						"path":       "review.go",
						"line_start": lineNum,
						"line_end":   lineNum,
						"side":       "head",
						"quote":      quote,
					},
				},
			},
			"recommendation": "Keep the verified state transition.",
			"confidence":     "high",
		})
	}

	reviewObj := map[string]any{
		"schema_version": "mulgae-provider-review-output.v1",
		"summary":        "Deterministic E27-T5 logic review summary.",
		"completeness":   "complete",
		"limitations":    []any{},
		"findings":       findings,
	}
	reviewBytes, err := json.Marshal(reviewObj)
	if err != nil {
		panic(err)
	}
	fence := strings.Repeat("`", 3)
	output := "# logic role report\n\n" + c.ReportNote + "\n\n" + fence + "json\n" + string(reviewBytes) + "\n" + fence
	if isExtraction {
		output = string(reviewBytes)
	}
	nonce := noncePattern.Find(prompt)
	if len(nonce) == 0 {
		panic("review or extraction expected completion nonce")
	}
	output += "\n" + string(nonce) + "\n"
	if err := os.WriteFile(paths[2], []byte(output), 0o600); err != nil {
		panic(err)
	}
	fmt.Println("MULGAE_FIXTURE_DONE")
	_, _ = input.ReadString('\n')
}
