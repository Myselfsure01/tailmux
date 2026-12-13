package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/GrowlyX/tailmux/internal/mux"
)

type exitNodes struct {
	Current *mux.ExitStatus    `json:"current"`
	Nodes   []mux.ExitNodeInfo `json:"nodes"`
}

// exitNode is `tailmux exit-node [list [filter] | use <node> | off]`.
func exitNode(cfg *mux.Config, args []string) error {
	sub := "list"
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	var en exitNodes
	if err := apiGet(cfg, "/exit-nodes", &en); err != nil {
		return err
	}
	switch sub {
	case "list", "ls":
		return listExitNodes(en, strings.Join(args, " "))
	case "use", "set":
		if len(args) == 0 {
			return fmt.Errorf("用法：tailmux exit-node use <name|name.tailnet|ip|country|city>")
		}
		n, err := pickExitNode(en.Nodes, strings.Join(args, " "))
		if err != nil {
			return err
		}
		return setExitNode(cfg, n.Tailnet, cmpOr(n.FQDN, n.ID))
	case "off", "none":
		return setExitNode(cfg, "", "")
	}
	return fmt.Errorf("用法：tailmux exit-node [list [filter] | use <node> | off]")
}

func listExitNodes(en exitNodes, filter string) error {
	if c := en.Current; c != nil {
		state := "使用中"
		if !c.Active {
			state = "未在使用，流量已被阻断：" + c.Error
		}
		fmt.Printf("出口节点：%s，经 %s（%s）\n\n", cmpOr(c.Name, c.Node), c.Tailnet, state)
	} else {
		fmt.Printf("出口节点：无（tailnet 之外的流量直连）\n\n")
	}
	if len(en.Nodes) == 0 {
		fmt.Println("你的 tailnet 中没有设备提供自己作为出口节点")
		return nil
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, " \t名称\tTAILNET\t位置\t状态")
	shown := 0
	for _, n := range en.Nodes {
		if filter != "" && !exitMatches(n, filter, true) {
			continue
		}
		shown++
		sel, st, loc := " ", "离线", ""
		if n.Selected {
			sel = "*"
		}
		if n.Online {
			st = "在线"
		}
		if n.Mullvad && !n.Online {
			st = "" // Mullvad's nodes don't report presence
		}
		if l := n.Location; l != nil {
			loc = strings.TrimPrefix(l.City+", "+l.Country, ", ")
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", sel, n.Name, n.Tailnet, loc, st)
	}
	tw.Flush()
	if shown == 0 {
		fmt.Printf("没有与 %q 匹配的\n", filter)
	}
	return nil
}

// exitMatches: name, MagicDNS name, name.tailnet, IP or ID; with loose,
// also substrings and places (country, country code, city).
func exitMatches(n mux.ExitNodeInfo, q string, loose bool) bool {
	q = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(q), "."))
	exact := []string{n.Name, n.FQDN, n.Name + "." + n.Tailnet, n.ID}
	exact = append(exact, n.IPs...)
	for _, s := range exact {
		if strings.EqualFold(s, q) {
			return true
		}
	}
	if !loose {
		return false
	}
	if l := n.Location; l != nil {
		for _, s := range []string{l.Country, l.CountryCode, l.City, l.CityCode} {
			if s != "" && strings.EqualFold(s, q) {
				return true
			}
		}
		if strings.Contains(strings.ToLower(l.Country+" "+l.City), q) {
			return true
		}
	}
	return strings.Contains(strings.ToLower(n.FQDN), q)
}

// pickExitNode finds the one exit node q means. A place ("se", "Sweden",
// "Stockholm") means the best node there, like the official client's
// "best available": the highest priority, online ones first.
func pickExitNode(nodes []mux.ExitNodeInfo, q string) (mux.ExitNodeInfo, error) {
	var exact, placed []mux.ExitNodeInfo
	for _, n := range nodes {
		switch {
		case exitMatches(n, q, false):
			exact = append(exact, n)
		case n.Location != nil && exitMatches(n, q, true):
			placed = append(placed, n)
		}
	}
	if len(exact) == 1 {
		return exact[0], nil
	}
	if len(exact) > 1 {
		var names []string
		for _, n := range exact {
			names = append(names, n.Name+"."+n.Tailnet)
		}
		return mux.ExitNodeInfo{}, fmt.Errorf("%q 存在于多个 tailnet 中；请指明哪个：%s", q, strings.Join(names, ", "))
	}
	if len(placed) == 0 {
		return mux.ExitNodeInfo{}, fmt.Errorf("没有出口节点与 %q 匹配（见 `tailmux exit-node list`）", q)
	}
	best := placed[0]
	for _, n := range placed[1:] {
		if (n.Online && !best.Online) || (n.Online == best.Online && n.Location.Priority > best.Location.Priority) {
			best = n
		}
	}
	return best, nil
}

func setExitNode(cfg *mux.Config, tailnet, node string) error {
	body, _ := json.Marshal(mux.ExitNodeConfig{Tailnet: tailnet, Node: node})
	req, _ := http.NewRequest("PUT", "http://"+cfg.HTTP+"/exit-node", bytes.NewReader(body))
	req.Header.Set("X-Tailmux", "1")
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{Proxy: nil}}).Do(req)
	if err != nil {
		return fmt.Errorf("`tailmux up` 在运行吗？%w", err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s", strings.TrimSpace(string(b)))
	}
	var r struct {
		Current *mux.ExitStatus `json:"current"`
	}
	json.Unmarshal(b, &r)
	switch c := r.Current; {
	case c == nil:
		fmt.Println("出口节点已关闭；tailnet 之外的流量直连")
	case c.Active:
		fmt.Printf("正在使用 %s（%s）作为出口节点\n", cmpOr(c.Name, c.Node), c.Tailnet)
	default:
		fmt.Printf("出口节点已设为 %s（%s），但尚不可用：%s\n", cmpOr(c.Name, c.Node), c.Tailnet, c.Error)
	}
	return nil
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
