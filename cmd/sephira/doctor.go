package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/capture/antigravity"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/capture/claudecode"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/capture/cline"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/capture/codex"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/capture/cursor"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/capture/gemini"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/capture/hermes"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/capture/opencode"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/capture/roo"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/capture/windsurf"
)

type doctorSource struct {
	name     string
	detect   func() (string, bool, error)
	discover func(time.Time) ([]string, error)
}

var doctorSources = []doctorSource{
	{"claude-code", claudecode.Detect, claudecode.Discover},
	{"codex", codex.Detect, codex.Discover},
	{"cursor", cursor.Detect, cursor.Discover},
	{"gemini", gemini.Detect, gemini.Discover},
	{"hermes", hermes.Detect, hermes.Discover},
	{"cline", cline.Detect, cline.Discover},
	{"roo", roo.Detect, roo.Discover},
	{"windsurf", windsurf.Detect, windsurf.Discover},
	{"opencode", opencode.Detect, opencode.Discover},
	{"antigravity", antigravity.Detect, antigravity.Discover},
}

type doctorRow struct {
	name   string
	path   string
	exists bool
	files  int
	err    error
}

func collectDoctorRows() []doctorRow {
	rows := make([]doctorRow, 0, len(doctorSources))
	for _, s := range doctorSources {
		row := doctorRow{name: s.name}
		path, exists, err := s.detect()
		row.path, row.exists = path, exists
		if err != nil {
			row.err = err
			rows = append(rows, row)
			continue
		}
		if exists {
			files, findErr := s.discover(time.Time{})
			if findErr != nil {
				row.err = findErr
			} else {
				row.files = len(files)
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// doctorJSON is one row of `sephira doctor -json`.
type doctorJSON struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Exists bool   `json:"exists"`
	Files  int    `json:"files"`
	Error  string `json:"error,omitempty"`
}

// runDoctor prints where each capture source looks for history, whether that
// path exists and how many session files it currently holds. It never opens
// the store, so it is safe to run before the first capture.
func runDoctor(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	asJSON := fs.Bool("json", false, "output rows as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *asJSON {
		rows := collectDoctorRows()
		outRows := make([]doctorJSON, 0, len(rows))
		for _, r := range rows {
			jr := doctorJSON{Name: r.name, Path: r.path, Exists: r.exists, Files: r.files}
			if r.err != nil {
				jr.Error = r.err.Error()
			}
			outRows = append(outRows, jr)
		}
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(outRows)
	}
	tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "SOURCE\tEXISTS\tFILES\tPATH")
	for _, r := range collectDoctorRows() {
		exists := "no"
		if r.exists {
			exists = "yes"
		}
		fmt.Fprintf(tw, "%s\t%s\t%d\t%s\n", r.name, exists, r.files, r.path)
		if r.err != nil {
			fmt.Fprintf(tw, "  error: %v\n", r.err)
		}
	}
	return tw.Flush()
}
