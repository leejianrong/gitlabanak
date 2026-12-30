<script lang="ts">
  import { commitLink, mrsLink } from "./routes";
  import { session } from "./session.svelte";
  import { canRun } from "./status";
  import type { Commit, MergeRequest, Project } from "./types";

  let { id, iid }: { id: number; iid: number } = $props();

  let version = $state(0);
  let error = $state("");
  const load = (id: number, iid: number, _v: number) =>
    Promise.all([
      session.api.get<Project>(`/projects/${id}`),
      session.api.get<MergeRequest>(`/projects/${id}/merge_requests/${iid}`),
      session.api.get<Commit[]>(`/projects/${id}/merge_requests/${iid}/commits`),
    ]);

  async function act(verb: "merge" | "close") {
    error = "";
    try {
      if (verb === "merge") await session.api.send("PUT", `/projects/${id}/merge_requests/${iid}/merge`);
      else await session.api.send("PUT", `/projects/${id}/merge_requests/${iid}`, { state_event: "close" });
      version++;
    } catch (e) {
      error = (e as Error).message;
    }
  }
</script>

{#key `${id}\n${iid}\n${version}`}
  {#await load(id, iid, version)}
    <p class="muted">Loading…</p>
  {:then [project, mr, commits]}
    <p><a href="/projects/{id}">Project</a> / <a href={mrsLink(id)}>Merge requests</a> / !{mr.iid}</p>
    <h1>{mr.title}</h1>
    <p><strong>{mr.state}</strong> · <code>{mr.source_branch}</code> → <code>{mr.target_branch}</code></p>
    <!-- text, never markup -->
    {#if mr.description}<pre class="desc">{mr.description}</pre>{/if}
    {#if mr.state === "opened" && canRun(project.permissions?.project_access?.access_level)}
      <p>
        <button onclick={() => act("merge")}>Merge</button>
        <button onclick={() => act("close")}>Close</button>
      </p>
    {/if}
    {#if error}<p role="alert" class="error">{error}</p>{/if}
    <h2>{commits.length} {commits.length === 1 ? "commit" : "commits"}</h2>
    <ul>
      {#each commits as c (c.id)}<li><a href={commitLink(id, c.id)}>{c.title}</a> <span class="muted">{c.short_id}</span></li>{/each}
    </ul>
  {:catch err}
    <p role="alert" class="error">{err.message}</p>
  {/await}
{/key}

<style>
  .desc {
    white-space: pre-wrap;
    padding: 0.5rem;
    background: #f6f8fa;
    border-radius: 6px;
  }
</style>
