<script lang="ts">
  import RefPicker from "./RefPicker.svelte";
  import { commitLink, commitsLink } from "./routes";
  import { session } from "./session.svelte";
  import type { Commit } from "./types";

  let { id, ref, page }: { id: number; ref: string; page: number } = $props();

  const load = (id: number, ref: string, page: number) =>
    session.api.page<Commit>(`/projects/${id}/repository/commits?${new URLSearchParams({ ref_name: ref, page: String(page), per_page: "20" })}`);
</script>

<p><a href="/projects/{id}">Project</a> / Commits on {ref}</p>
<RefPicker {id} current={ref} to={(r) => commitsLink(id, r)} />
{#key `${ref}\n${page}`}
  {#await load(id, ref, page)}
    <p class="muted">Loading…</p>
  {:then { items, next }}
    <ul class="commits">
      {#each items as c (c.id)}
        <li>
          <a href={commitLink(id, c.id)}>{c.title}</a>
          <span class="muted">{c.author_name} · {c.short_id} · {new Date(c.committed_date).toLocaleString()}</span>
        </li>
      {/each}
    </ul>
    <p>
      {#if page > 1}<a href={commitsLink(id, ref, page - 1)}>Newer</a>{/if}
      {#if next}<a href={commitsLink(id, ref, next)}>Older</a>{/if}
    </p>
  {:catch err}
    <p role="alert" class="error">{err.message}</p>
  {/await}
{/key}

<style>
  .commits {
    list-style: none;
    padding: 0;
  }
  .commits li {
    padding: 0.4rem 0;
    border-bottom: 1px solid #eaeef2;
    display: grid;
  }
</style>
