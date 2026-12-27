// starteredge is the standalone optional tunnel agent. It needs no control DB.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/edge"
)

var revision = "development"

func run(args []string) error {
	if len(args) > 0 && strings.HasPrefix(args[0], "service-") {
		return serviceCommand(args, os.Stdout)
	}
	if len(args) > 0 && args[0] == "diagnose" {
		return diagnoseCommand(args[1:], os.Stdout)
	}
	if len(args) == 1 && args[0] == "version" {
		info := agentmeta.Current()
		if info.Revision == "" {
			info.Revision = revision
		}
		return json.NewEncoder(os.Stdout).Encode(struct {
			Command string `json:"command"`
			agentmeta.Info
		}{Command: "starteredge", Info: info})
	}
	if len(args) == 0 || (args[0] != "run" && args[0] != "register") {
		return errors.New("usage: starteredge run|register -config /absolute/edge.json [-enrollment-file /private/enrollment.json]; starteredge diagnose -config /absolute/edge.json [-target HTTP_OR_HTTPS_ORIGIN] [-details]; starteredge version; starteredge service-install|service-status|service-register|service-start|service-stop|service-restart|service-uninstall|service-clean-preparation|service-adopt-layout|service-stage|service-stage-resume|service-discard-previous|service-switch|service-rollback|service-cancel-stage|service-upgrade-recover|service-upgrade-status -instance UUID [explicit local options]")
	}
	mode := args[0]
	fs := flag.NewFlagSet("starteredge", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	path := fs.String("config", "", "configuration path")
	material := fs.String("enrollment-file", "", "private one-time enrollment material")
	if e := fs.Parse(args[1:]); e != nil {
		return errors.New("invalid edge command options")
	}
	if *path == "" || fs.NArg() != 0 || mode == "register" && *material == "" || mode == "run" && *material != "" {
		return errors.New("invalid edge command options")
	}
	cfg, e := edge.LoadConfig(*path)
	if e != nil {
		return e
	}
	if strings.HasPrefix(cfg.ControlURL, "http://") {
		fmt.Fprintln(os.Stderr, "warning: controlURL uses plain HTTP; production deployments should reach the control plane through an HTTPS gateway")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	if mode == "register" {
		observation, err := edge.RegisterObserved(ctx, cfg, *material)
		if err != nil {
			// A finite observation does not retry the one-time exchange or expose
			// its material, destination, body, filesystem path or underlying error.
			_ = json.NewEncoder(os.Stdout).Encode(observation)
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]string{"status": "registered", "credential": "stored privately"})
	}
	stopResources := startResourceReporter(ctx)
	defer stopResources()
	return edge.RunObserved(ctx, cfg, func(event edge.StatusEvent) { _ = json.NewEncoder(os.Stdout).Encode(event) })
}

func diagnoseCommand(args []string, output io.Writer) error {
	fs := flag.NewFlagSet("diagnose", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	path := fs.String("config", "", "local configuration")
	target := fs.String("target", "", "one explicitly approved HTTP/HTTPS origin")
	details := fs.Bool("details", false, "include bounded DNS answers for the local operator")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 || *path == "" {
		return errors.New("invalid diagnose command options")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	cfg, err := edge.LoadConfig(*path)
	if err != nil {
		cfg = edge.Config{}
	}
	report := edge.Diagnose(ctx, cfg, edge.DiagnoseInput{TargetURL: *target, Details: *details})
	if err := json.NewEncoder(output).Encode(report); err != nil {
		return errors.New("diagnostic output unavailable")
	}
	if !report.Reachable {
		return edge.ErrDiagnosis
	}
	return nil
}
func main() {
	if e := run(os.Args[1:]); e != nil {
		fmt.Fprintln(os.Stderr, e.Error())
		os.Exit(1)
	}
}
