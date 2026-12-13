<script lang="ts">
  import { store } from "../lib/store.svelte";
  import { exitLabel } from "../lib/exit";
  import PageHeader from "../ui/PageHeader.svelte";
  import ExitList from "../ui/ExitList.svelte";
  import Icon from "../ui/Icon.svelte";

  let query = $state("");
  let e = $derived(store.exit);
</script>

<PageHeader title="出口节点" subtitle="通过另一台设备路由互联网流量。">
  <input class="field search" bind:value={query} aria-label="搜索出口节点" placeholder="搜索设备、国家和城市" type="search" autocomplete="off" />
</PageHeader>
<div class="scroll">
  <div class="body">
    <div class="current card" class:broken={e !== null && !e.active}>
      <span class="ic" class:on={e?.active} class:warn={e !== null && !e.active}><Icon name={e && !e.active ? "warning" : "globe"} size={18} /></span>
      <div class="text">
        {#if !e}
          <div class="title">未设置出口节点</div>
          <div class="sub secondary">互联网流量直接通过当前网络出站。</div>
        {:else}
          <div class="title">{exitLabel(e)} <span class="tn secondary">· {e.tailnet}</span></div>
          {#if e.active}
            <div class="sub secondary">未被任何 tailnet 认领的流量经 {e.fqdn || e.node} 出站，本地网络保持直连。</div>
          {:else}
            <div class="sub warn">{e.error ?? "当前不可用。"}</div>
            <div class="sub secondary">在恢复可用之前，未被任何 tailnet 认领的流量将被阻断，而不会直接出站。</div>
          {/if}
        {/if}
      </div>
      <span class="spacer"></span>
      {#if e}<span class="state" style:color={e.active ? "var(--green)" : "var(--orange)"}>{e.active ? "生效中" : "未生效"}</span>{/if}
    </div>
    {#if !store.status?.tun}
      <div class="note secondary">代理模式：只有使用 SOCKS5 或 HTTP 代理的应用才会经出口节点出站。在设置中开启 TUN 模式可覆盖所有应用。</div>
    {/if}
    <div class="choices"><ExitList {query} /></div>
  </div>
</div>

<style>
  .search { width: 260px; }
  .scroll { flex: 1; overflow-y: auto; min-height: 0; }
  .body { display: flex; flex-direction: column; gap: 12px; padding: 14px; background: var(--pane); border-radius: var(--radius); }
  .current, .choices { background: var(--surface); padding: 12px; border-radius: 10px; }
  .current { display: flex; align-items: center; gap: 12px; padding: 14px; }
  .ic { display: flex; color: var(--fg-2); flex: none; }
  .ic.on { color: var(--accent); }
  .ic.warn { color: var(--orange); }
  .text { overflow-wrap: anywhere; display: flex; flex-direction: column; gap: 3px; min-width: 0; }
  .title { font-size: 14px; font-weight: 600; }
  .tn { font-weight: 400; font-size: 12px; }
  .sub { font-size: 12px; }
  .warn { color: var(--orange); }
  .spacer { flex: 1; }
  .state { font-size: 12px; white-space: nowrap; }
  .note { font-size: 11px; padding: 0 4px; }
</style>
