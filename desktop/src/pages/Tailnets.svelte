<script lang="ts">
  import { store } from "../lib/store.svelte";
  import { manager } from "../lib/manager.svelte";
  import { needsSignature, running } from "../lib/api";
  import { color, formatBytes, stateWord } from "../lib/format";
  import PageHeader from "../ui/PageHeader.svelte";
  import PillSwitch from "../ui/PillSwitch.svelte";
  import Icon from "../ui/Icon.svelte";

  let confirm = $state<{ name: string; kind: "remove" | "logout" } | null>(null);
  let menuFor = $state<string | null>(null);
  let addDialog = $state<HTMLDialogElement>();
  let confirmDialog = $state<HTMLDialogElement>();

  $effect(() => {
    if (!addDialog) return;
    if (manager.showAdd && !addDialog.open) addDialog.showModal();
    if (!manager.showAdd && addDialog.open) addDialog.close();
  });
  $effect(() => {
    if (!confirmDialog) return;
    if (confirm && !confirmDialog.open) confirmDialog.showModal();
    if (!confirm && confirmDialog.open) confirmDialog.close();
  });

  function closeAdd() {
    manager.showAdd = false;
    manager.addedLoginURL = null;
    manager.error = null;
  }
  function stateColor(t: (typeof store.tailnets)[number]) {
    if ((t.auth_url || needsSignature(t) || t.error) && t.enabled) return "var(--orange)";
    return running(t) ? "var(--green)" : "var(--fg-2)";
  }
</script>

<svelte:window onclick={() => (menuFor = null)} onkeydown={(e) => { if (e.key === "Escape") menuFor = null; }} />

<PageHeader title="Tailnets" subtitle="{store.runningCount}/{store.tailnets.length} 已连接">
  <button class="btn prominent" onclick={() => (manager.showAdd = true)}><Icon name="plus" size={12} stroke={2.5} />添加 tailnet</button>
</PageHeader>
<div class="scroll">
  <div class="list">
    {#each store.tailnets as t, i (t.name)}
      {@const c = color(i)}
      {@const s = store.stats[t.name]}
      <div class="tcard card">
        <div class="top">
          <span class="dot" style:background={running(t) ? c : "rgb(var(--fg-rgb) / 0.2)"}></span>
          <span class="name">{t.name}</span>
          <span class="state" style:color={stateColor(t)}>{stateWord(t)}</span>
          <span class="spacer"></span>
          {#if t.auth_url}
            <button class="btn prominent" onclick={() => manager.openLogin(t.auth_url!)}>登录…</button>
          {/if}
          <PillSwitch label={t.name} disabled={store.pending.has(t.name)} on={t.enabled} tint={c} onchange={(on) => store.setEnabled(t.name, on)} />
          <span class="menu-wrap">
            <button class="more" title="{t.name} 的更多操作" aria-expanded={menuFor === t.name} onclick={(e) => { e.stopPropagation(); menuFor = menuFor === t.name ? null : t.name; }}>
              <Icon name="ellipsis" size={16} stroke={1.6} />
            </button>
            {#if menuFor === t.name}
              <div class="menu" role="group" aria-label="Tailnet 操作">
                {#if t.suffix}<button onclick={() => manager.copy(t.suffix!)}>复制 MagicDNS 后缀</button>{/if}
                {#if t.self_ips?.[0]}<button onclick={() => manager.copy(t.self_ips![0])}>复制本设备的 IP</button>{/if}
                <hr />
                {#if !t.auth_url}<button onclick={() => (confirm = { name: t.name, kind: "logout" })}>退出登录…</button>{/if}
                <button class="danger" onclick={() => (confirm = { name: t.name, kind: "remove" })}>移除…</button>
              </div>
            {/if}
          </span>
        </div>
        <div class="details">
          {#each [
            ["MagicDNS", t.suffix ?? "–"],
            ["本设备", t.self_ips?.[0] ?? "–"],
            ["设备", `${t.online}/${t.peers} 在线`],
            ["路由", String(t.routes?.length ?? 0)],
            ...(s ? [["已传输流量", formatBytes(s.rx_total + s.tx_total)]] : []),
          ] as [label, value]}
            <div class="detail">
              <div class="dl secondary">{label}</div>
              <div class="dv num selectable">{value}</div>
            </div>
          {/each}
        </div>
        {#if needsSignature(t) && t.lock?.sign_command}
          <div class="lock">
            <div class="lock-note">此 tailnet 启用了 Tailnet Lock，在本设备获得签名之前，其他设备会忽略它。请在有签名权限的设备上运行：</div>
            <div class="lock-cmd">
              <span class="mono selectable">{t.lock.sign_command}</span>
              <button class="btn" onclick={() => manager.copy(t.lock!.sign_command!)}>复制</button>
            </div>
          </div>
        {/if}
        {#if t.error && t.enabled}
          <div class="lock-note selectable">{t.error}</div>
        {/if}
        {#if t.routes?.length}
          <div class="routes mono secondary">{t.routes.join("   ")}</div>
        {/if}
      </div>
    {/each}
    {#if store.tailnets.length === 0}
      <div class="empty secondary">暂无 tailnet。添加一个即可开始。</div>
    {/if}
  </div>
</div>

<dialog bind:this={addDialog} aria-label="添加 tailnet" onclose={closeAdd} oncancel={closeAdd}>
  <div class="sheet">
    <h2>添加 tailnet</h2>
    {#if manager.addedLoginURL}
      <p>就快好了：使用拥有此 tailnet 的账号登录。</p>
      <div class="url mono secondary selectable">{manager.addedLoginURL}</div>
      <div class="actions">
        <button class="btn" onclick={closeAdd}>完成</button>
        <button class="btn prominent" onclick={() => manager.openLogin(manager.addedLoginURL!)}>打开登录页面</button>
      </div>
    {:else}
      <form onsubmit={(e) => { e.preventDefault(); void manager.addTailnet(); }}>
        <label><span>名称</span><input class="field" bind:value={manager.newName} placeholder="work" autocomplete="off" /></label>
        <label><span>控制服务器</span><input class="field" bind:value={manager.newControl} placeholder="Tailscale（留空）或 Headscale URL" autocomplete="off" /></label>
        <label><span>认证密钥</span><input class="field" type="password" bind:value={manager.newKey} placeholder="可选；留空则通过浏览器登录" autocomplete="off" /></label>
        <div class="note secondary">名称同时也是 DNS 后缀：设备地址为 host.name。</div>
        {#if manager.error}<div class="err">{manager.error}</div>{/if}
        <div class="actions">
          <button type="button" class="btn" onclick={closeAdd}>取消</button>
          <button type="submit" class="btn prominent" disabled={!manager.newName.trim() || manager.busy}>添加</button>
        </div>
      </form>
    {/if}
  </div>
</dialog>

<dialog bind:this={confirmDialog} aria-label="确认 tailnet 操作" onclose={() => (confirm = null)} oncancel={() => (confirm = null)}>
  <div class="sheet confirm">
    {#if confirm?.kind === "logout"}
      <h2>退出 {confirm.name}？</h2>
      <p class="secondary">本设备将离开该 tailnet，之后需要重新登录。</p>
    {:else}
      <h2>移除 {confirm?.name}？</h2>
      <p class="secondary">将移除 {confirm?.name} 并使本设备退出登录。重新添加时需要再次登录。</p>
    {/if}
    <div class="actions">
      <button class="btn" onclick={() => (confirm = null)}>取消</button>
      <button class="btn danger" onclick={() => {
        const c = confirm!;
        confirm = null;
        void (c.kind === "logout" ? manager.logout(c.name) : manager.remove(c.name));
      }}>{confirm?.kind === "logout" ? "退出登录" : "移除"}</button>
    </div>
  </div>
</dialog>

<style>
  .scroll { flex: 1; overflow-y: auto; min-height: 0; }
  .list { display: flex; flex-direction: column; gap: 10px; padding-bottom: 8px; }
  .tcard { padding: 16px; display: flex; flex-direction: column; gap: 10px; }
  .top { display: flex; align-items: center; gap: 10px; }
  .dot { width: 10px; height: 10px; border-radius: 50%; flex: none; }
  .name { font-size: 15px; font-weight: 600; overflow-wrap: anywhere; }
  .state { font-size: 11px; background: var(--surface); border-radius: 14px; padding: 4px 8px; white-space: nowrap; }
  .lock { display: flex; flex-direction: column; gap: 6px; margin-top: 10px; }
  .lock-note { font-size: 12px; color: var(--orange); }
  .lock-cmd { display: flex; align-items: center; gap: 8px; font-size: 11px; }
  .lock-cmd span { flex: 1; word-break: break-all; }
  .spacer { flex: 1; }
  .menu-wrap { position: relative; display: flex; }
  .more { border: none; background: none; padding: 2px; color: var(--fg-2); display: flex; border-radius: 6px; }
  .more:hover { color: var(--fg); background: rgb(var(--fg-rgb) / 0.08); }
  .menu { position: absolute; right: 0; top: 24px; z-index: 5; min-width: 200px; padding: 4px; border-radius: 8px; background: var(--bg); border: 1px solid var(--field-border); box-shadow: 0 8px 24px rgb(0 0 0 / 0.2); display: flex; flex-direction: column; }
  .menu button { text-align: left; border: none; background: none; padding: 5px 10px; border-radius: 5px; font-size: 13px; }
  .menu button:hover { background: var(--accent); color: #fff; }
  .menu button.danger { color: var(--red); }
  .menu button.danger:hover { color: #fff; }
  .menu hr { border: none; border-top: 1px solid var(--field-border); margin: 4px 6px; }
  .details { display: grid; grid-template-columns: 1.5fr 1.25fr 1fr .65fr 1fr; gap: 10px; background: var(--surface); padding: 12px; border-radius: 9px; overflow-wrap: anywhere; }
  .detail { display: flex; flex-direction: column; gap: 2px; }
  .dl { font-size: 11px; }
  .dv { font-size: 12px; }
  .routes { font-size: 11px; white-space: pre-wrap; display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
  .empty { padding: 40px; text-align: center; }

  .sheet { width: 460px; padding: 24px; border-radius: 12px; background: var(--pane); display: flex; flex-direction: column; gap: 16px; }
  .sheet.confirm { width: 380px; }
  h2 { margin: 0; font-size: 18px; font-weight: 700; }
  p { margin: 0; }
  form { display: flex; flex-direction: column; gap: 10px; }
  label { display: grid; grid-template-columns: 110px 1fr; align-items: center; gap: 10px; font-size: 13px; }
  .note { font-size: 11px; }
  .err { font-size: 12px; color: var(--orange); }
  .url { font-size: 11px; word-break: break-all; }
  .actions { display: flex; justify-content: flex-end; gap: 8px; }
</style>
