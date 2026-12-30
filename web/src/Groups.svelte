<script lang="ts">
  import { router } from "./router.svelte";
  import { session } from "./session.svelte";
  import type { Group } from "./types";

  let name = $state("");
  let path = $state("");
  let error = $state("");

  const groups = session.api.get<Group[]>("/groups?per_page=100");

  async function create(e: SubmitEvent) {
    e.preventDefault();
    error = "";
    try {
      const g = await session.api.send<Group>("POST", "/groups", { name, path: path || name });
      router.go(`/groups/${g.id}`);
    } catch (err) {
      error = (err as Error).message;
    }
  }
</script>

<h1>Groups</h1>
{#await groups}
  <p class="muted">Loading…</p>
{:then list}
  {#if list.length === 0}
    <p class="muted">You are not in any group yet.</p>
  {:else}
    <ul>{#each list as g (g.id)}<li><a href={`/groups/${g.id}`}>{g.full_path}</a></li>{/each}</ul>
  {/if}
{:catch err}
  <p role="alert" class="error">{err.message}</p>
{/await}
<h2>New group</h2>
<form onsubmit={create}>
  <label>Name <input bind:value={name} required /></label>
  <label>Path <input bind:value={path} placeholder="same as name" /></label>
  <button type="submit">Create group</button>
</form>
{#if error}<p role="alert" class="error">{error}</p>{/if}

<style>
  form {
    display: flex;
    flex-wrap: wrap;
    gap: 0.75rem;
    align-items: end;
  }
  label {
    display: grid;
    gap: 0.25rem;
  }
</style>
