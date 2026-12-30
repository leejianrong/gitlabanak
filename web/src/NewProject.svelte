<script lang="ts">
  import { router } from "./router.svelte";
  import { session } from "./session.svelte";
  import type { Group, Project } from "./types";

  let { namespace }: { namespace: number } = $props();

  let name = $state("");
  let path = $state("");
  let chosen = $state<number | null>(null);
  let error = $state("");
  const ns = $derived(chosen ?? namespace);
  const groups = session.api.get<Group[]>("/groups?per_page=100");

  async function create(e: SubmitEvent) {
    e.preventDefault();
    error = "";
    try {
      const p = await session.api.send<Project>("POST", "/projects", { name, path: path || name, ...(ns && { namespace_id: ns }) });
      router.go(`/projects/${p.id}`);
    } catch (err) {
      error = (err as Error).message;
    }
  }
</script>

<p><a href="/">Projects</a> / New</p>
<h1>New project</h1>
<form onsubmit={create}>
  <label>Where
    <select value={ns} onchange={(e) => (chosen = Number(e.currentTarget.value))}>
      <option value={0}>{session.user?.username} (personal)</option>
      {#await groups then list}
        {#each list as g (g.id)}<option value={g.id}>{g.full_path}</option>{/each}
      {/await}
    </select>
  </label>
  <label>Name <input bind:value={name} required /></label>
  <label>Path <input bind:value={path} placeholder="same as name" /></label>
  <button type="submit">Create project</button>
</form>
{#if error}<p role="alert" class="error">{error}</p>{/if}

<style>
  form {
    display: grid;
    gap: 0.75rem;
    max-width: 30rem;
  }
  label {
    display: grid;
    gap: 0.25rem;
  }
</style>
