package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/XUJiahua/starter/server/internal/starter/verifier"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func main() {
	flags := flag.NewFlagSet("starterverify", flag.ExitOnError)
	repo := flags.String("repo", "", "clean tracked source worktree")
	candidate := flags.String("candidate", "", "reviewed candidate directory (executes code)")
	out := flags.String("report", "", "new JSON report path outside source/candidate")
	_ = flags.Parse(os.Args[1:])
	if *repo == "" || *candidate == "" || *out == "" || flags.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "usage: starterverify -repo <worktree> -candidate <directory> -report <new-file>")
		os.Exit(2)
	}
	source, e1 := filepath.Abs(*repo)
	bundle, e2 := filepath.Abs(*candidate)
	report, e3 := filepath.Abs(*out)
	if e1 != nil || e2 != nil || e3 != nil {
		fmt.Fprintln(os.Stderr, "invalid paths")
		os.Exit(2)
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(report))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	report = filepath.Join(parent, filepath.Base(report))
	for _, root := range []string{source, bundle} {
		resolved, e := filepath.EvalSymlinks(root)
		if e != nil {
			fmt.Fprintln(os.Stderr, e)
			os.Exit(2)
		}
		rel, _ := filepath.Rel(resolved, report)
		if rel == "." || (!strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && rel != "..") {
			fmt.Fprintln(os.Stderr, "report must be outside source/candidate")
			os.Exit(2)
		}
	}
	file, err := os.OpenFile(report, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	// Environment jobs retain raw diagnostics in their encrypted-export family.
	// Standalone invocations use a private sibling outside source/candidate.
	logs := report + ".private"
	if home := os.Getenv("STARTER_PREVIEW_HOME"); home != "" {
		logs, err = environmentLogs(home)
	} else {
		err = os.Mkdir(logs, 0700)
	}
	if err != nil {
		file.Close()
		fmt.Fprintln(os.Stderr, "cannot create private evidence directory")
		os.Exit(2)
	}
	result := verifier.VerifyWithLogs(ctx, source, bundle, logs)
	metadata, _ := json.Marshal(map[string]string{"report": report, "baselineCommit": result.BaselineCommit, "candidateSha256": result.CandidateSHA256})
	if err = os.WriteFile(filepath.Join(logs, "context.json"), metadata, 0600); err != nil {
		file.Close()
		fmt.Fprintln(os.Stderr, "cannot retain private verification context")
		os.Exit(1)
	}
	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")
	err = encoder.Encode(result)
	closeErr := file.Close()
	if err != nil || closeErr != nil {
		fmt.Fprintln(os.Stderr, "cannot write report")
		os.Exit(1)
	}
	fmt.Printf("%s: %d/%d; roles %d/%d; query %d/%d; report %s\n", result.Status, result.Passed, result.Expected, result.RolePassed, result.RoleExpected, result.QueryPassed, result.QueryExpected, report)
	if result.Status != "passed" {
		fmt.Fprintln(os.Stderr, result.Error)
		os.Exit(1)
	}
}

// A fresh environment has no runs yet. Create only the owned private child;
// never repair permissions or follow an existing symlink supplied as state.
func environmentLogs(home string) (string, error) {
	resolved, err := filepath.EvalSymlinks(home)
	if err != nil || !filepath.IsAbs(home) || resolved != filepath.Clean(home) {
		return "", fmt.Errorf("private evidence path must be absolute without symlinks")
	}
	privateDirectory := func(path string) error {
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		owner, ok := info.Sys().(*syscall.Stat_t)
		if !info.IsDir() || info.Mode().Perm() != 0700 || !ok || owner.Uid != uint32(os.Getuid()) {
			return fmt.Errorf("unsafe private evidence directory")
		}
		return nil
	}
	if err := privateDirectory(home); err != nil {
		return "", err
	}
	runs := filepath.Join(home, "runs")
	if err := os.Mkdir(runs, 0700); err != nil && !os.IsExist(err) {
		return "", err
	}
	if err := privateDirectory(runs); err != nil {
		return "", err
	}
	return os.MkdirTemp(runs, "independent-verifier-")
}
