<script lang="ts">
  import { router } from "./router.svelte";
  import { treeLink } from "./routes";
  import { session } from "./session.svelte";
  import type { Named } from "./types";

  let { id, current, to = (ref: string) => treeLink(id, ref) }: { id: number; current: string; to?: (ref: string) => string } = $props();

  const refs = $derived(
    Promise.all([
      session.api.get<Named[]>(`/projects/${id}/repository/branches?per_page=100`),
      session.api.get<Named[]>(`/projects/${id}/repository/tags?per_page=100`),
    ]),
  );
</script>

{#await refs then [branches, tags]}
  <label>
    Ref
    <select value={current} onchange={(e) => router.go(to(e.currentTarget.value))}>
      {#if !branches.some((b) => b.name === current) && !tags.some((t) => t.name === current)}
        <option value={current}>{current}</option>
      {/if}
      <optgroup label="Branches">
        {#each branches as b (b.name)}<option value={b.name}>{b.name}</option>{/each}
      </optgroup>
      {#if tags.length}
        <optgroup label="Tags">
          {#each tags as t (t.name)}<option value={t.name}>{t.name}</option>{/each}
        </optgroup>
      {/if}
    </select>
  </label>
{/await}
