<script lang="ts">
  import { store } from "../lib/store.svelte";
  import { manager } from "../lib/manager.svelte";
  import { invoke } from "../lib/bridge";
  import PageHeader from "../ui/PageHeader.svelte";
  import PillSwitch from "../ui/PillSwitch.svelte";
  import Icon from "../ui/Icon.svelte";

  /// Middle truncation, like macOS, so the file name stays visible.
  const middle = (s: string, n: number) => (s.length <= n ? s : s.slice(0, Math.ceil(n / 2) - 1) + "…" + s.slice(-Math.floor(n / 2)));
  let os = $derived(store.info?.os ?? "linux");
  let device = $derived(os === "windows" ? "PC" : "computer");
  let updateLine = $derived.by(() => {
    const u = store.status?.update;
    if (!u) return `tailmux ${store.status?.version ?? ""}`;
    if (u.available) return `tailmux ${u.latest ?? ""} 已发布（当前版本 ${u.current}）`;
    return `tailmux ${u.current} 已是最新版本`;
  });
  let tunHelp = $derived(
    os === "windows"
      ? "需要 tailmux 服务（以 Windows 服务形式运行）。关闭后仅保留 SOCKS5 和 HTTP 代理。"
      : "服务必须以 root 身份运行。关闭 TUN 后仅使用 SOCKS5 和 HTTP 代理。",
  );
  // Offer the installer when TUN is being turned on; it needs the
  // service. Offline is handled by the OfflineView instead.
  let configTun = $derived(manager.config?.config.tun?.enabled ?? false);
  let showService = $derived(manager.tun && !configTun);
</script>

<PageHeader title="设置" subtitle="服务相关更改将在重启后生效。">
  <button class="btn prominent" onclick={() => manager.saveSettings()} disabled={manager.busy}>保存</button>
</PageHeader>
<div class="scroll">
  <div class="form">
    {#if manager.restartPending}
      <div class="restart">
        <span class="ric"><Icon name="refresh" size={15} /></span>
        <span>已保存。重启服务以应用更改。</span>
        <span class="spacer"></span>
        <button class="btn" onclick={() => manager.restartService()}>立即重启</button>
      </div>
    {/if}

    <section>
      <h3>本设备</h3>
      <div class="group">
        <label class="line"><span>设备名</span><input class="field" bind:value={manager.hostname} placeholder="tailmux-{store.info?.hostname ?? device}" autocomplete="off" /></label>
        <div class="help secondary">本设备在每个 tailnet 中显示的名称。</div>
      </div>
    </section>

    <section>
      <h3>网络</h3>
      <div class="group">
        <div class="line"><span>TUN 模式：所有应用均可访问 tailnet</span><span class="spacer"></span><PillSwitch label="TUN 模式" on={manager.tun} onchange={(on) => (manager.tun = on)} /></div>
        <div class="help secondary">{tunHelp}</div>
        <div class="line"><button class="btn" onclick={() => manager.repair()} disabled={manager.busy}>修复网络</button><span class="help secondary">重新应用路由和 DNS，并刷新 DNS 缓存。</span></div>
      </div>
    </section>

    {#if showService}
      <section>
        <h3>服务</h3>
        <div class="group">
          <div class="line">
            <button class="btn" onclick={() => manager.installService()} disabled={manager.busy}>安装服务…</button>
            <span class="help secondary">将 tailmux 安装为系统服务{os === "windows" ? "（需要管理员权限）" : "（需要输入密码）"}。</span>
          </div>
        </div>
      </section>
    {/if}

    <section>
      <h3>更新</h3>
      <div class="group">
        <div class="line"><span>自动安装更新</span><span class="spacer"></span><PillSwitch label="自动安装更新" on={manager.autoUpdate} onchange={(on) => (manager.autoUpdate = on)} /></div>
        <div class="line"><span class="secondary">{updateLine}</span><span class="spacer"></span><button class="btn" onclick={() => manager.checkForUpdates()} disabled={manager.busy}>立即检查</button></div>
      </div>
    </section>

    <section>
      <h3>应用</h3>
      <div class="group">
        <div class="line"><span>登录时启动</span><span class="spacer"></span><PillSwitch label="登录时启动" on={manager.loginItem} onchange={(on) => manager.setLoginItem(on)} /></div>
        <div class="line">
          <button class="btn" onclick={() => manager.restartService()} disabled={manager.busy}>重启服务</button>
          <button class="btn" onclick={() => invoke("quit")}>退出 tailmux</button>
        </div>
      </div>
    </section>

    {#if manager.config}
      <section>
        <h3>文件</h3>
        <div class="group">
          {#each [["配置", manager.config.path], ["状态", manager.config.state_dir]] as [label, path]}
            <div class="line">
              <span class="flabel">{label}</span>
              <span class="path mono selectable" title={path}>{middle(path, 64)}</span>
              <button class="btn plain" title="复制路径" onclick={() => manager.copy(path)}><Icon name="copy" size={13} /></button>
            </div>
          {/each}
        </div>
      </section>
    {/if}
  </div>
</div>

<style>
  .scroll { flex: 1; overflow-y: auto; min-height: 0; }
  .form { display: flex; flex-direction: column; gap: 18px; padding: 15px; background: var(--pane); border-radius: var(--radius); }
  .restart { display: flex; align-items: center; gap: 10px; padding: 12px; border-radius: 10px; background: rgb(10 122 255 / 0.08); }
  .ric { color: var(--accent); display: flex; }
  section { display: flex; flex-direction: column; gap: 6px; }
  h3 { margin: 0 0 2px 4px; font-size: 13px; font-weight: 600; text-transform: none; }
  .group { border-radius: 10px; background: var(--surface); padding: 4px 12px; }
  .line { display: flex; align-items: center; gap: 12px; min-height: 40px; padding: 4px 0; font-size: 13px; }
  .line + .line, .help + .line { border-top: 1px solid rgb(var(--fg-rgb) / 0.06); }
  .line input { max-width: 55%; margin-left: auto; background: var(--pane); }
  .help { font-size: 11px; padding: 0 0 8px; }
  .spacer { flex: 1; }
  .flabel { width: 60px; flex: none; }
  .path { font-size: 11px; flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
</style>
