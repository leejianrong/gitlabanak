<script lang="ts">
  import RefPicker from "./RefPicker.svelte";
  import { blobLink, treeLink } from "./routes";
  import { session } from "./session.svelte";
  import type { TreeItem } from "./types";

  let { id, ref, path }: { id: number; ref: string; path: string } = $props();

  const pageSize = 100;
  const load = (id: number, ref: string, path: string) =>
    session.api.get<TreeItem[]>(`/projects/${id}/repository/tree?${new URLSearchParams({ ref, path, per_page: String(pageSize) })}`);
  const crumbs = $derived(path ? path.split("/").map((name, i, all) => ({ name, path: all.slice(0, i + 1).join("/") })) : []);
  // folders first, then files, each by name
  const sorted = (items: TreeItem[]) => [...items].sort((a, b) => Number(b.type === "tree") - Number(a.type === "tree") || a.name.localeCompare(b.name));
</script>

<p><a href="/projects/{id}">Project</a> / <a href={treeLink(id, ref)}>{ref}</a>{#each crumbs as c (c.path)} / <a href={treeLink(id, ref, c.path)}>{c.name}</a>{/each}</p>
<RefPicker {id} current={ref} />
{#key ref + "\n" + path}
  {#await load(id, ref, path)}
    <p class="muted">Loading…</p>
  {:then items}
    {#if items.length === 0}
      <p class="muted">This folder is empty.</p>
    {:else}
      <ul class="files">
        {#each sorted(items) as it (it.id + it.path)}
          <li>
            {#if it.type === "tree"}
              <a href={treeLink(id, ref, it.path)}>📁 {it.name}</a>
            {:else}
              <a href={blobLink(id, ref, it.path)}>{it.name}</a>
            {/if}
          </li>
        {/each}
      </ul>
      {#if items.length === pageSize}<p class="muted">Showing the first {pageSize} entries.</p>{/if}
    {/if}
  {:catch err}
    <p role="alert" class="error">{err.message}</p>
  {/await}
{/key}

<style>
  .files {
    list-style: none;
    padding: 0;
  }
  .files li {
    padding: 0.2rem 0;
  }
</style>
