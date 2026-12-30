<script lang="ts">
  import Secret from "./Secret.svelte";
  import { session } from "./session.svelte";
  import type { Group } from "./types";

  let fresh = $state("");
  let error = $state("");
  const groups = session.api.get<Group[]>("/groups?per_page=100");

  async function reset(g: Group) {
    error = fresh = "";
    try {
      fresh = (await session.api.send<{ token: string }>("POST", `/groups/${g.id}/runners/reset_registration_token`)).token;
    } catch (err) {
      error = (err as Error).message;
    }
  }
</script>

<h2>Runners</h2>
<p class="muted">Give a group's registration token to <code>gitlab-runner register</code>. Resetting it makes the old one stop working.</p>
{#if fresh}<Secret label="New registration token." value={fresh} />{/if}
{#if error}<p role="alert" class="error">{error}</p>{/if}
{#await groups}
  <p class="muted">Loading…</p>
{:then list}
  {#if list.length === 0}
    <p class="muted">No groups yet. Create one through the API first.</p>
  {:else}
    <ul>
      {#each list as g (g.id)}
        <li>{g.full_path} <button onclick={() => reset(g)}>Reset registration token</button></li>
      {/each}
    </ul>
  {/if}
{:catch err}
  <p role="alert" class="error">{err.message}</p>
{/await}
