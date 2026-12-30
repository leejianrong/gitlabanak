<script lang="ts">
  import { pipelineLink, pipelinesLink } from "./routes";
  import { session } from "./session.svelte";
  import { statusMark } from "./status";
  import type { Pipeline } from "./types";

  let { id, page }: { id: number; page: number } = $props();

  const load = (id: number, page: number) => session.api.page<Pipeline>(`/projects/${id}/pipelines?page=${page}&per_page=20`);
</script>

<p><a href="/projects/{id}">Project</a> / Pipelines</p>
{#key `${id}\n${page}`}
  {#await load(id, page)}
    <p class="muted">Loading…</p>
  {:then { items, next }}
    {#if items.length === 0}
      <p class="muted">No pipelines.</p>
    {:else}
      <ul>
        {#each items as pl (pl.id)}
          <li>
            <a href={pipelineLink(id, pl.id)}>#{pl.id}</a>
            {statusMark(pl.status)} <code>{pl.ref}</code>
            <span class="muted">{pl.sha.slice(0, 8)} · {new Date(pl.created_at).toLocaleString()}</span>
          </li>
        {/each}
      </ul>
    {/if}
    <p>
      {#if page > 1}<a href={pipelinesLink(id, page - 1)}>Newer</a>{/if}
      {#if next}<a href={pipelinesLink(id, next)}>Older</a>{/if}
    </p>
  {:catch err}
    <p role="alert" class="error">{err.message}</p>
  {/await}
{/key}
