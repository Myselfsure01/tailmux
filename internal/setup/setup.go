// Package setup is `tailmux setup`: a terminal UI for writing the config
// and logging each tailnet in, so nobody has to hand-edit JSON.
package setup

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"

	"github.com/GrowlyX/tailmux/internal/mux"
)

// Run opens the setup UI on the config at path (created if missing).
func Run(path string) error {
	cfg, err := mux.ReadConfig(path)
	if err != nil {
		return err
	}
	// tsnet logs through the standard logger; keep it off the screen.
	log.SetOutput(io.Discard)
	defer log.SetOutput(os.Stderr)
	m := newModel(path, cfg)
	final, err := tea.NewProgram(m).Run()
	if fm, ok := final.(*model); ok && fm.login != nil && fm.login.mux != nil {
		fm.login.mux.Close()
	}
	return err
}

type screen int

const (
	screenList screen = iota
	screenForm
	screenLogin
)

type model struct {
	path   string
	cfg    *mux.Config
	cursor int
	screen screen
	dirty  bool
	note   string
	quitOK bool // q pressed once with unsaved changes
	width  int

	form     *huh.Form
	formDone func()

	daemon map[string]mux.TailnetStatus // from a running daemon, if any
	login  *loginState
}

func newModel(path string, cfg *mux.Config) *model {
	// Write down where existing logins live before anything is renamed.
	cfg.PinStates()
	m := &model{path: path, cfg: cfg, width: 80}
	if len(cfg.Tailnets) == 0 {
		m.note = "尚无 tailnet。按 a 添加一个。"
	}
	return m
}

// effective is the config with defaults filled in, for addresses and
// state paths. Errors (say, zero tailnets) just mean fewer defaults.
func (m *model) effective() *mux.Config {
	b, _ := json.Marshal(m.cfg)
	var c mux.Config
	json.Unmarshal(b, &c)
	c.Normalize()
	return &c
}

// --- messages ---

type daemonMsg map[string]mux.TailnetStatus
type tickMsg time.Time

func tick() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m *model) pollDaemon() tea.Cmd {
	addr := m.effective().HTTP
	return func() tea.Msg {
		c := &http.Client{Timeout: 800 * time.Millisecond, Transport: &http.Transport{Proxy: nil}}
		resp, err := c.Get("http://" + addr + "/status")
		if err != nil {
			return daemonMsg(nil)
		}
		defer resp.Body.Close()
		var st mux.Status
		if json.NewDecoder(resp.Body).Decode(&st) != nil {
			return daemonMsg(nil)
		}
		out := daemonMsg{}
		for _, t := range st.Tailnets {
			out[t.Name] = t
		}
		return out
	}
}

func (m *model) Init() tea.Cmd { return tea.Batch(m.pollDaemon(), tick()) }

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
	case daemonMsg:
		m.daemon = msg
		return m, nil
	case tickMsg:
		cmds := []tea.Cmd{tick()}
		if m.screen != screenLogin || m.login.viaDaemon {
			cmds = append(cmds, m.pollDaemon())
		}
		if m.screen == screenLogin {
			m.login.refresh(m)
		}
		return m, tea.Batch(cmds...)
	case loginStartedMsg:
		if m.login != nil {
			m.login.started(msg)
		}
		return m, nil
	case loggedOutMsg:
		if m.login != nil && m.login == msg.from {
			m.login.err = ""
			if msg.err != nil {
				m.login.err = msg.err.Error()
			}
			m.login.opened[msg.name] = false
			m.login.refresh(m)
		}
		return m, m.pollDaemon()
	}

	switch m.screen {
	case screenForm:
		return m.updateForm(msg)
	case screenLogin:
		return m.updateLogin(msg)
	}
	if k, ok := msg.(tea.KeyPressMsg); ok {
		return m.updateList(k)
	}
	return m, nil
}

func (m *model) updateList(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	n := len(m.cfg.Tailnets)
	key := k.String()
	if key != "q" {
		m.quitOK = false
	}
	switch key {
	case "up", "k":
		if m.cursor > 0 {
			m.cursor--
		}
	case "down", "j":
		if m.cursor < n-1 {
			m.cursor++
		}
	case "K", "shift+up":
		if m.cursor > 0 {
			t := m.cfg.Tailnets
			t[m.cursor], t[m.cursor-1] = t[m.cursor-1], t[m.cursor]
			m.cursor--
			m.changed("已上移。靠前的 tailnet 在冲突时优先。")
		}
	case "J", "shift+down":
		if m.cursor < n-1 {
			t := m.cfg.Tailnets
			t[m.cursor], t[m.cursor+1] = t[m.cursor+1], t[m.cursor]
			m.cursor++
			m.changed("已下移。")
		}
	case "a":
		return m, m.tailnetForm(-1)
	case "e", "enter":
		if n > 0 {
			return m, m.tailnetForm(m.cursor)
		}
	case "d", "backspace", "delete":
		if n > 0 {
			name := m.cfg.Tailnets[m.cursor].Name
			m.cfg.Tailnets = slices.Delete(m.cfg.Tailnets, m.cursor, m.cursor+1)
			for k, v := range m.cfg.Pins {
				if v == name {
					delete(m.cfg.Pins, k)
				}
			}
			if e := m.cfg.ExitNode; e != nil && strings.EqualFold(e.Tailnet, name) {
				m.cfg.ExitNode = nil
			}
			m.cursor = max(0, min(m.cursor, len(m.cfg.Tailnets)-1))
			m.changed("已移除 " + name + "。")
		}
	case "t":
		m.cfg.TUN.Enabled = !m.cfg.TUN.Enabled
		if m.cfg.TUN.Enabled {
			m.changed("TUN 模式已开启：所有应用都可到达 tailnet。需要 root（sudo）。")
		} else {
			m.changed("TUN 模式已关闭：仅代理模式。")
		}
	case "p":
		return m, m.pinsForm()
	case "o":
		return m, m.settingsForm()
	case "s":
		m.save()
	case "l":
		if n == 0 {
			m.note = "先添加一个 tailnet。"
			return m, nil
		}
		if m.dirty {
			m.save()
		}
		return m, m.startLogin()
	case "q", "esc", "ctrl+c":
		if m.dirty && !m.quitOK && key != "ctrl+c" {
			m.quitOK = true
			m.note = "有未保存的更改。按 s 保存，再按 q 放弃。"
			return m, nil
		}
		return m, tea.Quit
	}
	return m, nil
}

func (m *model) changed(note string) {
	m.dirty = true
	m.note = note
}

func (m *model) save() {
	if err := m.cfg.Save(m.path); err != nil {
		m.note = "保存失败：" + err.Error()
		return
	}
	m.dirty = false
	m.note = "已保存到 " + m.path + "。按 l 登录。"
	if m.daemon != nil {
		m.note = "已保存。重启守护进程以使其生效（brew services restart tailmux）。"
	}
}

// --- forms ---

func (m *model) openForm(f *huh.Form, done func()) tea.Cmd {
	m.form = f.WithTheme(huh.ThemeFunc(huh.ThemeCharm)).WithShowHelp(true).WithWidth(min(m.width-4, 72))
	m.formDone = done
	m.screen = screenForm
	return m.form.Init()
}

func (m *model) updateForm(msg tea.Msg) (tea.Model, tea.Cmd) {
	if k, ok := msg.(tea.KeyPressMsg); ok && k.String() == "esc" {
		m.screen = screenList
		m.note = "已取消。"
		return m, nil
	}
	f, cmd := m.form.Update(msg)
	if ff, ok := f.(*huh.Form); ok {
		m.form = ff
	}
	switch m.form.State {
	case huh.StateCompleted:
		m.formDone()
		m.screen = screenList
		return m, nil
	case huh.StateAborted:
		m.screen = screenList
		m.note = "已取消。"
		return m, nil
	}
	return m, cmd
}

func (m *model) tailnetForm(idx int) tea.Cmd {
	var tn mux.TailnetConfig
	if idx >= 0 {
		tn = m.cfg.Tailnets[idx]
	}
	name, control, key := tn.Name, tn.ControlURL, tn.AuthKey
	orig := tn.Name
	title := "添加 tailnet"
	if idx >= 0 {
		title = "编辑 " + orig
	}
	f := huh.NewForm(huh.NewGroup(
		huh.NewNote().Title(title).Description("每个 tailnet 一条。tailmux 将每个作为独立设备加入。"),
		huh.NewInput().Title("名称").
			Description("短标签。也可作 DNS 后缀：web.<name>").
			Placeholder("work").Value(&name).
			Validate(func(s string) error {
				s = strings.ToLower(strings.TrimSpace(s))
				if s == "" || strings.ContainsAny(s, ". /\t") {
					return fmt.Errorf("一个词，不要点或空格")
				}
				for _, t := range m.cfg.Tailnets {
					if t.Name == s && s != orig {
						return fmt.Errorf("%q 已存在", s)
					}
				}
				return nil
			}),
		huh.NewInput().Title("控制服务器").
			Description("留空使用 Tailscale。为 Headscale 设置 URL。").
			Placeholder("https://controlplane.tailscale.com").Value(&control).
			Validate(func(s string) error {
				if s != "" && !strings.HasPrefix(s, "https://") && !strings.HasPrefix(s, "http://") {
					return fmt.Errorf("必须以 https:// 开头")
				}
				return nil
			}),
		huh.NewInput().Title("认证密钥（可选）").
			Description("留空：通过浏览器登录。env:VAR 从环境变量读取。").
			EchoMode(huh.EchoModePassword).Value(&key),
	))
	return m.openForm(f, func() {
		tn.Name = strings.ToLower(strings.TrimSpace(name))
		tn.ControlURL = strings.TrimSpace(control)
		tn.AuthKey = strings.TrimSpace(key)
		if idx < 0 {
			state, err := m.cfg.NewState(m.effective().StateDir, tn.Name)
			if err != nil {
				m.note = "无法添加 " + tn.Name + "：" + err.Error()
				return
			}
			tn.State = state
			m.cfg.Tailnets = append(m.cfg.Tailnets, tn)
			m.cursor = len(m.cfg.Tailnets) - 1
			m.changed("已添加 " + tn.Name + "。按 s 保存，按 l 登录。")
			return
		}
		m.cfg.Tailnets[idx] = tn
		if orig != tn.Name {
			for k, v := range m.cfg.Pins {
				if v == orig {
					m.cfg.Pins[k] = tn.Name
				}
			}
			if e := m.cfg.ExitNode; e != nil && strings.EqualFold(e.Tailnet, orig) {
				e.Tailnet = tn.Name
			}
		}
		m.changed("已更新 " + tn.Name + "。")
	})
}

func (m *model) pinsForm() tea.Cmd {
	var lines []string
	for k, v := range m.cfg.Pins {
		lines = append(lines, k+" = "+v)
	}
	slices.Sort(lines)
	text := strings.Join(lines, "\n")
	names := make([]string, 0, len(m.cfg.Tailnets))
	for _, t := range m.cfg.Tailnets {
		names = append(names, t.Name)
	}
	f := huh.NewForm(huh.NewGroup(
		huh.NewText().Title("固定项").
			Description("将子网或域名强制指向一个 tailnet，每行一条：\n  10.0.0.0/24 = home\n  corp.internal = work\nTailnet：" + strings.Join(names, ", ")).
			Value(&text).Lines(8).
			Validate(func(s string) error { _, err := parsePins(s, names); return err }),
	))
	return m.openForm(f, func() {
		pins, _ := parsePins(text, names)
		m.cfg.Pins = pins
		m.changed(fmt.Sprintf("%d 个固定项。", len(pins)))
	})
}

func parsePins(s string, names []string) (map[string]string, error) {
	out := map[string]string{}
	for i, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		k, v = strings.TrimSpace(k), strings.ToLower(strings.TrimSpace(v))
		if !ok || k == "" || v == "" {
			return nil, fmt.Errorf("第 %d 行：应为 <子网或域名> = <tailnet>", i+1)
		}
		if !slices.Contains(names, v) {
			return nil, fmt.Errorf("第 %d 行：没有名为 %q 的 tailnet", i+1, v)
		}
		out[k] = v
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func (m *model) settingsForm() tea.Cmd {
	eff := m.effective()
	host, socks, httpAddr := m.cfg.Hostname, m.cfg.SOCKS5, m.cfg.HTTP
	cgnat := m.cfg.TUN.CGNAT
	auto := m.cfg.Updates.AutoEnabled()
	f := huh.NewForm(huh.NewGroup(
		huh.NewInput().Title("设备名称").Description("本机在每个 tailnet 中的显示方式。").
			Placeholder(eff.Hostname).Value(&host),
		huh.NewInput().Title("SOCKS5 地址").Placeholder(eff.SOCKS5).Value(&socks),
		huh.NewInput().Title("HTTP 代理 / API 地址").Description("菜单栏应用和 `tailmux status` 使用此地址。").
			Placeholder(eff.HTTP).Value(&httpAddr),
		huh.NewConfirm().Title("在 TUN 模式下，也路由 100.64.0.0/10？").
			Description("关闭则将 Tailscale 自己的网段留给官方应用。").Value(&cgnat),
		huh.NewConfirm().Title("自动安装更新？").
			Description("每隔几小时检查、安装并重启自身。关闭：仅通知。").Value(&auto),
	))
	return m.openForm(f, func() {
		m.cfg.Hostname, m.cfg.SOCKS5, m.cfg.HTTP = strings.TrimSpace(host), strings.TrimSpace(socks), strings.TrimSpace(httpAddr)
		m.cfg.TUN.CGNAT = cgnat
		if auto {
			m.cfg.Updates.Auto = nil // the default
		} else {
			m.cfg.Updates.Auto = &auto
		}
		m.changed("设置已更新。")
	})
}

// --- views ---

var (
	accent  = lipgloss.Color("#7D56F4")
	green   = lipgloss.Color("#3FB950")
	orange  = lipgloss.Color("#E3A03A")
	dim     = lipgloss.Color("#8B8B8B")
	title   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFFFFF")).Background(accent).Padding(0, 1)
	faint   = lipgloss.NewStyle().Foreground(dim)
	sel     = lipgloss.NewStyle().Foreground(accent).Bold(true)
	okStyle = lipgloss.NewStyle().Foreground(green)
	warn    = lipgloss.NewStyle().Foreground(orange)
	box     = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("#444444")).Padding(0, 1)
)

func (m *model) View() tea.View {
	var s string
	switch m.screen {
	case screenForm:
		s = m.header() + "\n\n" + m.form.View()
	case screenLogin:
		s = m.loginView()
	default:
		s = m.listView()
	}
	v := tea.NewView(s)
	v.AltScreen = true
	return v
}

func (m *model) header() string {
	d := ""
	if m.dirty {
		d = warn.Render(" • 未保存")
	}
	return title.Render("tailmux setup") + "  " + faint.Render(m.path) + d
}

func (m *model) listView() string {
	var b strings.Builder
	b.WriteString(m.header() + "\n\n")
	if len(m.cfg.Tailnets) == 0 {
		b.WriteString(faint.Render("  （无 tailnet）") + "\n")
	}
	eff := m.effective()
	for i, t := range m.cfg.Tailnets {
		cur := "  "
		name := fmt.Sprintf("%-18s", t.Name)
		if i == m.cursor {
			cur = sel.Render("▸ ")
			name = sel.Render(name)
		}
		control := "tailscale"
		if t.ControlURL != "" {
			control = strings.TrimPrefix(strings.TrimPrefix(t.ControlURL, "https://"), "http://")
		}
		auth := "浏览器"
		if t.AuthKey != "" {
			auth = "认证密钥"
		}
		fmt.Fprintf(&b, "%s%d  %s %s %s %s\n", cur, i+1, name,
			faint.Render(fmt.Sprintf("%-22s", trunc(control, 22))),
			faint.Render(fmt.Sprintf("%-9s", auth)),
			m.statusCell(t.Name, filepath.Join(eff.StateDir, t.State)))
	}
	b.WriteString("\n")
	tun := faint.Render("关闭")
	if m.cfg.TUN.Enabled {
		tun = okStyle.Render("开启") + faint.Render("（以 root 运行）")
	}
	fmt.Fprintf(&b, "  TUN 模式  %s     代理 %s  %s\n", tun, faint.Render(eff.SOCKS5), faint.Render(eff.HTTP))
	if len(m.cfg.Pins) > 0 {
		fmt.Fprintf(&b, "  固定项    %s\n", faint.Render(fmt.Sprintf("%d", len(m.cfg.Pins))))
	}
	if m.daemon != nil {
		b.WriteString("  守护进程  " + okStyle.Render("运行中") + "\n")
	} else {
		b.WriteString("  守护进程  " + faint.Render("未运行") + "\n")
	}
	b.WriteString("\n")
	if m.note != "" {
		b.WriteString("  " + m.note + "\n\n")
	}
	b.WriteString(faint.Render("  a 添加 · e 编辑 · d 删除 · J/K 排序 · t TUN · p 固定项 · o 选项 · l 登录 · s 保存 · q 退出"))
	return b.String()
}

func (m *model) statusCell(name, dir string) string {
	if st, ok := m.daemon[name]; ok {
		return stateLabel(st)
	}
	if _, err := os.Stat(filepath.Join(dir, "tailscaled.state")); err == nil {
		return faint.Render("○ 之前已登录")
	}
	return faint.Render("· 未加入")
}

func stateLabel(st mux.TailnetStatus) string {
	switch {
	case !st.Enabled:
		return faint.Render("○ 关闭")
	case st.AuthURL != "" || st.State == "NeedsLogin":
		return warn.Render("! 需要登录")
	case st.State == "Running":
		return okStyle.Render(fmt.Sprintf("● 已连接（%d/%d 在线）", st.Online, st.Peers))
	case st.State == "":
		return faint.Render("… 正在启动")
	}
	return faint.Render("… " + strings.ToLower(st.State))
}

func trunc(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}

// --- login ---

type loginState struct {
	viaDaemon bool
	mux       *mux.Mux
	cancel    context.CancelFunc
	err       string
	cursor    int
	statuses  []mux.TailnetStatus
	opened    map[string]bool
}

type loginStartedMsg struct {
	m   *mux.Mux
	err error
}

type loggedOutMsg struct {
	from *loginState // replies to an earlier login screen are dropped
	name string
	err  error
}

// logout signs the device out of one tailnet and starts a new login, in
// the daemon if one runs, else in setup's own tailnets.
func (m *model) logout(name string) tea.Cmd {
	addr, l := m.effective().HTTP, m.login
	x, viaDaemon := l.mux, l.viaDaemon
	reply := func(err error) tea.Msg { return loggedOutMsg{l, name, err} }
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if !viaDaemon {
			if x == nil {
				return reply(fmt.Errorf("tailnet 仍在启动中"))
			}
			return reply(x.Logout(ctx, name))
		}
		req, _ := http.NewRequestWithContext(ctx, "POST", "http://"+addr+"/tailnets/"+url.PathEscape(name)+"/logout", nil)
		req.Header.Set("X-Tailmux", "1")
		resp, err := (&http.Client{Transport: &http.Transport{Proxy: nil}}).Do(req)
		if err != nil {
			return reply(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			b, _ := io.ReadAll(resp.Body)
			return reply(fmt.Errorf("退出登录：%s", strings.TrimSpace(string(b))))
		}
		return reply(nil)
	}
}

func (m *model) startLogin() tea.Cmd {
	m.screen = screenLogin
	m.login = &loginState{opened: map[string]bool{}}
	if m.daemon != nil {
		// The daemon owns the state dir; log in through it.
		m.login.viaDaemon = true
		m.login.refresh(m)
		return nil
	}
	cfg := m.effective()
	ctx, cancel := context.WithCancel(context.Background())
	m.login.cancel = cancel
	return func() tea.Msg {
		x := mux.New(cfg, mux.Options{})
		if err := x.Start(ctx); err != nil {
			x.Close()
			return loginStartedMsg{err: err}
		}
		return loginStartedMsg{m: x}
	}
}

func (l *loginState) started(msg loginStartedMsg) {
	if msg.err != nil {
		l.err = msg.err.Error()
		return
	}
	l.mux = msg.m
}

func (l *loginState) refresh(m *model) {
	switch {
	case l.viaDaemon:
		l.statuses = l.statuses[:0]
		for _, t := range m.cfg.Tailnets {
			st, ok := m.daemon[t.Name]
			if !ok {
				st = mux.TailnetStatus{Name: t.Name, State: "不在运行中的守护进程中；请重启它", Enabled: true}
			}
			l.statuses = append(l.statuses, st)
		}
	case l.mux != nil:
		l.statuses = l.mux.Status().Tailnets
	}
}

func (l *loginState) stop() {
	if l.cancel != nil {
		l.cancel()
	}
	if l.mux != nil {
		l.mux.Close()
		l.mux = nil
	}
}

func (m *model) updateLogin(msg tea.Msg) (tea.Model, tea.Cmd) {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	l := m.login
	switch k.String() {
	case "up", "k":
		if l.cursor > 0 {
			l.cursor--
		}
	case "down", "j":
		if l.cursor < len(l.statuses)-1 {
			l.cursor++
		}
	case "enter", "o":
		if l.cursor < len(l.statuses) {
			if u := l.statuses[l.cursor].AuthURL; u != "" {
				openBrowser(u)
				l.opened[l.statuses[l.cursor].Name] = true
			}
		}
	case "x":
		if l.cursor < len(l.statuses) {
			return m, m.logout(l.statuses[l.cursor].Name)
		}
	case "esc", "q", "ctrl+c":
		l.stop()
		m.screen = screenList
		m.note = m.loginSummary()
		if k.String() == "ctrl+c" {
			return m, tea.Quit
		}
		return m, m.pollDaemon()
	}
	return m, nil
}

func (m *model) loginSummary() string {
	ok := 0
	for _, s := range m.login.statuses {
		if s.State == "Running" {
			ok++
		}
	}
	return fmt.Sprintf("%d/%d 个 tailnet 已登录。", ok, len(m.cfg.Tailnets))
}

func (m *model) loginView() string {
	l := m.login
	var b strings.Builder
	b.WriteString(title.Render("tailmux setup · 登录") + "\n\n")
	if l.viaDaemon {
		b.WriteString(faint.Render("  正在通过运行中的守护进程登录。") + "\n\n")
	}
	if l.err != "" {
		b.WriteString(warn.Render("  "+l.err) + "\n\n")
	}
	if len(l.statuses) == 0 && l.err == "" {
		b.WriteString(faint.Render("  正在启动 tailnet…") + "\n")
	}
	done := 0
	for i, st := range l.statuses {
		cur := "  "
		name := fmt.Sprintf("%-18s", st.Name)
		if i == l.cursor {
			cur = sel.Render("▸ ")
			name = sel.Render(name)
		}
		if st.State == "Running" {
			done++
		}
		line := fmt.Sprintf("%s%s %s", cur, name, stateLabel(st))
		if st.State == "Running" && len(st.SelfIPs) > 0 {
			line += faint.Render("  " + st.Suffix + "  " + st.SelfIPs[0])
		}
		b.WriteString(line + "\n")
		if st.AuthURL != "" {
			hint := "按 enter 打开"
			if l.opened[st.Name] {
				hint = "已打开；请完成登录"
			}
			b.WriteString("      " + faint.Render(st.AuthURL+"  ("+hint+")") + "\n")
		}
	}
	b.WriteString("\n")
	if n := len(l.statuses); n > 0 && done == n {
		b.WriteString(okStyle.Render(fmt.Sprintf("  全部 %d 个 tailnet 已连接。", n)) + " " + faint.Render("按 esc 返回。") + "\n")
		b.WriteString(faint.Render("  下一步："+startHint(m.cfg.TUN.Enabled)) + "\n")
	} else {
		b.WriteString(faint.Render("  每个登录页属于一个 tailnet：用拥有它的账号登录。") + "\n")
	}
	b.WriteString("\n" + faint.Render("  ↑/↓ 选择 · enter 打开登录页 · x 退出登录 · esc 返回"))
	return box.Render(b.String())
}

func startHint(tun bool) string {
	if tun {
		return "sudo brew services start tailmux  （或：sudo tailmux up）"
	}
	return "brew services start tailmux  （或：tailmux up）"
}

func openBrowser(url string) {
	cmd := "xdg-open"
	if runtime.GOOS == "darwin" {
		cmd = "open"
	}
	exec.Command(cmd, url).Start()
}
