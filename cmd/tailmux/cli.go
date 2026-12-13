package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"

	"github.com/GrowlyX/tailmux/internal/mux"
	"github.com/GrowlyX/tailmux/internal/tscli"
)

// runCLI is `tailmux cli [-profile name|*] <tailscale args>`: the
// tailscale CLI, built into tailmux, run against one tailnet's node, or
// each in turn.
func runCLI(cfgPath string, args []string) error {
	fs := flag.NewFlagSet("tailmux cli", flag.ContinueOnError)
	fs.StringVar(&cfgPath, "config", cfgPath, "配置文件")
	profile := fs.String("profile", "", "要在其上运行的 tailnet，或 '*' 依次对每个运行（默认：唯一一个）")
	fs.Usage = func() {
		fmt.Fprint(os.Stderr, "用法：tailmux cli [-profile tailnet|'*'] <tailscale command> [args]\n\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.Arg(0) == "ssh" {
		// tailscale ssh re-runs its own binary as the ProxyCommand and
		// replaces itself with ssh, which would take the socket with it.
		return errors.New("直接用 `ssh host` 即可经 tailmux 到达每个 tailnet（或使用 `ProxyCommand tailmux nc %h %p`）")
	}
	cfg, err := mux.LoadConfig(cfgPath)
	if err != nil {
		return err
	}
	var s mux.Status
	if err := apiGet(cfg, "/status", &s); err != nil {
		return err
	}
	var names []string
	for _, t := range s.Tailnets {
		names = append(names, t.Name)
	}

	switch {
	case *profile == "*":
		return eachTailnet(cfgPath, names, fs.Args())
	case *profile == "" && len(names) == 1:
		*profile = names[0]
	case *profile == "":
		return fmt.Errorf("用 -profile 选择一个 tailnet：%s，或用 '*' 对每个运行", strings.Join(names, ", "))
	case !slices.Contains(names, *profile):
		return fmt.Errorf("没有 tailnet %q；现有 %s", *profile, strings.Join(names, ", "))
	}
	err = tscli.Run(context.Background(), cfg.HTTP, *profile, fs.Args())
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	return err
}

// eachTailnet runs the command once per tailnet, each in its own process
// (the tailscale CLI keeps state between runs), and tags every line of
// output with the tailnet it came from.
func eachTailnet(cfgPath string, names, args []string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	var failed []string
	for _, name := range names {
		cmd := exec.Command(exe, append([]string{"cli", "-config", cfgPath, "-profile", name, "--"}, args...)...)
		// Shared, like a shell loop: each child reads what the one before left.
		cmd.Stdin = os.Stdin
		stdout, _ := cmd.StdoutPipe()
		stderr, _ := cmd.StderrPipe()
		if err := cmd.Start(); err != nil {
			return err
		}
		var wg sync.WaitGroup
		wg.Add(2)
		go prefixLines(&wg, os.Stdout, stdout, name)
		go prefixLines(&wg, os.Stderr, stderr, name)
		wg.Wait()
		if cmd.Wait() != nil {
			failed = append(failed, name)
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("在以下 tailnet 上失败：%s", strings.Join(failed, ", "))
	}
	return nil
}

func prefixLines(wg *sync.WaitGroup, w io.Writer, r io.Reader, name string) {
	defer wg.Done()
	sc := bufio.NewScanner(r)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		fmt.Fprintf(w, "[%s] %s\n", name, sc.Text())
	}
	io.Copy(io.Discard, r) // a line too long for the buffer: don't block the child
}
