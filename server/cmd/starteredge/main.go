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
	"path/filepath"
	"reflect"
	"strings"
	"syscall"

	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/edge"
)

var revision = "development"

func registrationStored() {
	fmt.Fprintln(os.Stderr, "凭据已安全存储。请启动 Agent 并在控制台验证连接。")
	fmt.Fprintln(os.Stderr, "Credential stored. Start the Agent, then verify the connection in the console.")
}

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
		return errors.New("usage: starteredge run -instance UUID | register -instance UUID -control-origin https://CONTROL; starteredge diagnose -config /absolute/edge.json [-target HTTP_OR_HTTPS_ORIGIN] [-details]; starteredge version; starteredge service-install|service-status|service-register|service-start|service-stop|service-restart|service-uninstall|service-clean-preparation|service-adopt-layout|service-stage|service-stage-resume|service-discard-previous|service-switch|service-rollback|service-cancel-stage|service-upgrade-recover|service-upgrade-status -instance UUID [explicit local options]")
	}
	mode := args[0]
	fs := flag.NewFlagSet("starteredge", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	path := fs.String("config", "", "configuration path")
	instance := fs.String("instance", "", "canonical Agent UUID")
	var origin string
	var pipe bool
	if mode == "register" {
		fs.StringVar(&origin, "control-origin", "", "exact approved HTTPS control origin")
		fs.BoolVar(&pipe, "code-stdin", false, "read a single code from a private pipe")
	}
	if fs.Parse(args[1:]) != nil || fs.NArg() != 0 || *instance != "" && !agentmeta.CanonicalUUID(*instance) {
		return errors.New("invalid edge command options")
	}
	if *path == "" {
		base, err := os.UserConfigDir()
		if err != nil || !agentmeta.CanonicalUUID(*instance) || !filepath.IsAbs(base) {
			return edge.ErrAgentConfig
		}
		*path = filepath.Join(base, "starteredge", *instance, "edge.json")
	}
	cfg, e := edge.LoadConfig(*path)
	if e != nil {
		return e
	}
	if cfg.AgentID == "" {
		cfg.AgentID = *instance
	}
	if !agentmeta.CanonicalUUID(cfg.AgentID) || *instance != "" && cfg.AgentID != *instance {
		return edge.ErrAgentConfig
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	if mode == "register" {
		if origin != cfg.ControlURL || !agentmeta.CanonicalUUID(*instance) || edge.CheckRegistration(cfg) != nil {
			return edge.ErrAgentConfig
		}
		code, err := readCode(ctx, *instance, origin, pipe)
		if err != nil {
			return err
		}
		defer clear(code)
		// The file may have been replaced while the operator was typing.
		verified, err := edge.LoadConfig(*path)
		if err != nil {
			return err
		}
		if verified.AgentID == "" {
			verified.AgentID = *instance
		}
		if !reflect.DeepEqual(verified, cfg) {
			return edge.ErrAgentConfig
		}
		observation, err := edge.RegisterObserved(ctx, verified, code)
		if err != nil {
			// A finite observation does not retry the one-time exchange or expose
			// its material, destination, body, filesystem path or underlying error.
			_ = json.NewEncoder(os.Stdout).Encode(observation)
			return err
		}
		if !pipe {
			registrationStored()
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
