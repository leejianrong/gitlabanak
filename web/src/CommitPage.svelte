<script lang="ts">
  import { session } from "./session.svelte";
  import type { Commit, FileDiff } from "./types";

  let { id, sha }: { id: number; sha: string } = $props();

  const load = (id: number, sha: string) =>
    Promise.all([
      session.api.get<Commit>(`/projects/${id}/repository/commits/${encodeURIComponent(sha)}`),
      session.api.get<FileDiff[]>(`/projects/${id}/repository/commits/${encodeURIComponent(sha)}/diff?per_page=100`),
    ]);
  const kind = (line: string) => (line.startsWith("+") ? "add" : line.startsWith("-") ? "del" : line.startsWith("@@") ? "hunk" : "");
</script>

{#key sha}
  {#await load(id, sha)}
    <p class="muted">Loading…</p>
  {:then [c, files]}
    <p><a href="/projects/{id}">Project</a> / {c.short_id}</p>
    <h1>{c.title}</h1>
    {#if c.message.trim() !== c.title}<pre class="message">{c.message}</pre>{/if}
    <p class="muted">{c.author_name} · {new Date(c.committed_date).toLocaleString()} · <code>{c.id}</code></p>
    <h2>{files.length} changed {files.length === 1 ? "file" : "files"}</h2>
    {#each files as f (f.old_path + "\n" + f.new_path)}
      <section>
        <h3>
          {f.new_file ? "Added" : f.deleted_file ? "Deleted" : f.renamed_file ? "Renamed" : "Changed"}
          <code>{f.deleted_file ? f.old_path : f.new_path}</code>
        </h3>
        {#if f.binary}
          <p class="muted">Binary file.</p>
        {:else}
          <pre class="diff">{#each f.diff.split("\n") as line, i (i)}<span class={kind(line)}>{line}
</span>{/each}</pre>
        {/if}
      </section>
    {/each}
  {:catch err}
    <p role="alert" class="error">{err.message}</p>
  {/await}
{/key}

<style>
  .diff,
  .message {
    overflow: auto;
    padding: 0.5rem;
    background: #f6f8fa;
    border: 1px solid #d0d7de;
    border-radius: 6px;
    tab-size: 4;
  }
  .add {
    background: #dafbe1;
  }
  .del {
    background: #ffebe9;
  }
  .hunk {
    color: #59636e;
  }
  span {
    display: inline-block;
    min-width: 100%;
  }
</style>
