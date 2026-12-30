<script lang="ts">
  import Secret from "./Secret.svelte";
  import SshKeys from "./SshKeys.svelte";
  import { session } from "./session.svelte";
  import type { AccessToken } from "./types";

  const scopes = ["api", "read_api", "read_repository", "write_repository"];
  let name = $state("");
  let scope = $state("api");
  let fresh = $state(""); // the plaintext of a just-created token; lives only in this component
  let error = $state("");
  let version = $state(0);

  const load = (_v: number) => session.api.get<AccessToken[]>("/personal_access_tokens?per_page=100");

  async function create(e: SubmitEvent) {
    e.preventDefault();
    error = fresh = "";
    try {
      const t = await session.api.send<{ token: string }>("POST", `/users/${session.user?.id}/personal_access_tokens`, { name, scopes: [scope] });
      fresh = t.token;
      name = "";
      version++;
    } catch (err) {
      error = (err as Error).message;
    }
  }

  async function revoke(id: number) {
    error = "";
    try {
      await session.api.send("DELETE", `/personal_access_tokens/${id}`);
      version++;
    } catch (err) {
      error = (err as Error).message;
    }
  }
</script>

<h1>Access tokens and keys</h1>
<h2>Access tokens</h2>
<form onsubmit={create}>
  <label>Name <input bind:value={name} required /></label>
  <label>Scope
    <select bind:value={scope}>{#each scopes as s (s)}<option>{s}</option>{/each}</select>
  </label>
  <button type="submit">Create token</button>
</form>
{#if fresh}<Secret label="Your new token." value={fresh} />{/if}
{#if error}<p role="alert" class="error">{error}</p>{/if}
{#key version}
  {#await load(version)}
    <p class="muted">Loading…</p>
  {:then tokens}
    {#if tokens.length === 0}
      <p class="muted">No tokens.</p>
    {:else}
      <table>
        <thead><tr><th>Name</th><th>Scopes</th><th>Created</th><th></th></tr></thead>
        <tbody>
          {#each tokens as t (t.id)}
            <tr>
              <td>{t.name}</td>
              <td>{t.scopes.join(", ")}</td>
              <td>{new Date(t.created_at).toLocaleDateString()}</td>
              <td>{#if t.active}<button onclick={() => revoke(t.id)}>Revoke</button>{:else}<span class="muted">revoked</span>{/if}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    {/if}
  {:catch err}
    <p role="alert" class="error">{err.message}</p>
  {/await}
{/key}
<SshKeys />

<style>
  form {
    display: flex;
    flex-wrap: wrap;
    gap: 0.75rem;
    align-items: end;
    margin-bottom: 1rem;
  }
  label {
    display: grid;
    gap: 0.25rem;
  }
  th,
  td {
    text-align: left;
    padding: 0.25rem 0.75rem 0.25rem 0;
  }
</style>
