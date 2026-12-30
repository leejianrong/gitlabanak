<script lang="ts">
  import { mrLink, mrsLink, newMrLink } from "./routes";
  import { session } from "./session.svelte";
  import type { MergeRequest } from "./types";

  let { id, state }: { id: number; state: string } = $props();

  const load = (id: number, state: string) => session.api.page<MergeRequest>(`/projects/${id}/merge_requests?state=${state}&per_page=50`);
</script>

<p><a href="/projects/{id}">Project</a> / Merge requests</p>
<p>
  {#each ["opened", "merged", "closed"] as s (s)}
    {#if s === state}<strong>{s}</strong>{:else}<a href={mrsLink(id, s)}>{s}</a>{/if}
  {/each}
  · <a href={newMrLink(id)}>New merge request</a>
</p>
{#key `${id}\n${state}`}
  {#await load(id, state)}
    <p class="muted">Loading…</p>
  {:then { items }}
    {#if items.length === 0}
      <p class="muted">No {state} merge requests.</p>
    {:else}
      <ul>
        {#each items as m (m.iid)}
          <li><a href={mrLink(id, m.iid)}>!{m.iid} {m.title}</a> <span class="muted"><code>{m.source_branch}</code> → <code>{m.target_branch}</code></span></li>
        {/each}
      </ul>
    {/if}
  {:catch err}
    <p role="alert" class="error">{err.message}</p>
  {/await}
{/key}
