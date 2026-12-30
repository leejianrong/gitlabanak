<script lang="ts">
  import { router } from "./router.svelte";
  import { mrLink, mrsLink } from "./routes";
  import { session } from "./session.svelte";
  import type { MergeRequest, Named } from "./types";

  let { id }: { id: number } = $props();

  let source = $state("");
  let target = $state("");
  let title = $state("");
  let description = $state("");
  let error = $state("");
  const branches = $derived(session.api.get<Named[]>(`/projects/${id}/repository/branches?per_page=100`));

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    error = "";
    try {
      const mr = await session.api.send<MergeRequest>("POST", `/projects/${id}/merge_requests`, {
        source_branch: source,
        target_branch: target,
        title,
        description,
      });
      router.go(mrLink(id, mr.iid));
    } catch (err) {
      error = (err as Error).message;
    }
  }
</script>

<p><a href="/projects/{id}">Project</a> / <a href={mrsLink(id)}>Merge requests</a> / New</p>
<h1>New merge request</h1>
{#await branches then list}
  <form onsubmit={submit}>
    <label>Source branch
      <select bind:value={source} required>
        <option value="" disabled>Choose…</option>
        {#each list as b (b.name)}<option value={b.name}>{b.name}</option>{/each}
      </select>
    </label>
    <label>Target branch
      <select bind:value={target} required>
        <option value="" disabled>Choose…</option>
        {#each list as b (b.name)}<option value={b.name}>{b.name}</option>{/each}
      </select>
    </label>
    <label>Title <input bind:value={title} required /></label>
    <label>Description <textarea bind:value={description} rows="4"></textarea></label>
    {#if error}<p role="alert" class="error">{error}</p>{/if}
    <button type="submit">Create</button>
  </form>
{:catch err}
  <p role="alert" class="error">{err.message}</p>
{/await}

<style>
  form {
    display: grid;
    gap: 0.75rem;
    max-width: 36rem;
  }
  label {
    display: grid;
    gap: 0.25rem;
  }
</style>
