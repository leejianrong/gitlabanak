<script lang="ts">
  import { blobLink, treeLink } from "./routes";
  import { session } from "./session.svelte";
  import { decodeText, formatSize } from "./text";
  import type { RepoFile } from "./types";

  let { id, ref, path }: { id: number; ref: string; path: string } = $props();

  const maxShown = 1024 * 1024;
  const file = (path: string) => encodeURIComponent(path);
  // text is null for a binary file
  const load = async (id: number, ref: string, path: string) => {
    const f = await session.api.get<RepoFile>(`/projects/${id}/repository/files/${file(path)}?${new URLSearchParams({ ref })}`);
    return { f, text: f.size > maxShown ? null : decodeText(f.content) };
  };
  const dir = $derived(path.includes("/") ? path.slice(0, path.lastIndexOf("/")) : "");
</script>

<p><a href="/projects/{id}">Project</a> / <a href={treeLink(id, ref)}>{ref}</a> / <a href={treeLink(id, ref, dir)}>{dir || "(top)"}</a> / {path.split("/").pop()}</p>
{#key ref + "\n" + path}
  {#await load(id, ref, path)}
    <p class="muted">Loading…</p>
  {:then { f, text }}
    <p class="muted">
      {formatSize(f.size)} ·
      <a href={`/api/v4/projects/${id}/repository/files/${file(path)}/raw?${new URLSearchParams({ ref })}`}>Raw</a>
      · <a href={blobLink(id, ref, path)}>Permalink</a>
    </p>
    {#if f.size > maxShown}
      <p>This file is larger than {formatSize(maxShown)}; use Raw.</p>
    {:else}
      {#if text === null}
        <p>This is a binary file; use Raw to download it.</p>
      {:else}
        <!-- text, never markup: Svelte escapes it -->
        <pre>{text}</pre>
      {/if}
    {/if}
  {:catch err}
    <p role="alert" class="error">{err.message}</p>
  {/await}
{/key}

<style>
  pre {
    overflow: auto;
    padding: 0.75rem;
    background: #f6f8fa;
    border: 1px solid #d0d7de;
    border-radius: 6px;
    tab-size: 4;
  }
</style>
