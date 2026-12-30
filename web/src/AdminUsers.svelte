<script lang="ts">
  import { session } from "./session.svelte";
  import type { AccountUser } from "./types";

  let username = $state("");
  let name = $state("");
  let email = $state("");
  let password = $state("");
  let admin = $state(false);
  let error = $state("");
  let version = $state(0);

  const load = (_v: number) => session.api.get<AccountUser[]>("/users?per_page=100");

  async function create(e: SubmitEvent) {
    e.preventDefault();
    error = "";
    try {
      await session.api.send("POST", "/users", { username, name: name || username, email, password, admin });
      username = name = email = password = "";
      admin = false;
      version++;
    } catch (err) {
      error = (err as Error).message;
    }
  }

  async function setBlocked(u: AccountUser, block: boolean) {
    error = "";
    try {
      await session.api.send("POST", `/users/${u.id}/${block ? "block" : "unblock"}`);
      version++;
    } catch (err) {
      error = (err as Error).message;
    }
  }
</script>

<h2>Users</h2>
<form onsubmit={create}>
  <label>Username <input bind:value={username} required /></label>
  <label>Name <input bind:value={name} /></label>
  <label>Email <input type="email" bind:value={email} required /></label>
  <label>Password <input type="password" bind:value={password} autocomplete="new-password" required minlength="12" /></label>
  <label class="check"><input type="checkbox" bind:checked={admin} /> Administrator</label>
  <button type="submit">Create user</button>
</form>
{#if error}<p role="alert" class="error">{error}</p>{/if}
{#key version}
  {#await load(version)}
    <p class="muted">Loading…</p>
  {:then users}
    <table>
      <thead><tr><th>Username</th><th>Name</th><th>State</th><th></th></tr></thead>
      <tbody>
        {#each users as u (u.id)}
          <tr>
            <td>{u.username}{u.is_admin ? " (admin)" : ""}</td>
            <td>{u.name}</td>
            <td>{u.state}</td>
            <td>
              {#if u.id !== session.user?.id}
                <button onclick={() => setBlocked(u, u.state !== "blocked")}>{u.state === "blocked" ? "Unblock" : "Block"}</button>
              {/if}
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
  {:catch err}
    <p role="alert" class="error">{err.message}</p>
  {/await}
{/key}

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
  .check {
    display: flex;
    align-items: center;
  }
  th,
  td {
    text-align: left;
    padding: 0.25rem 0.75rem 0.25rem 0;
  }
</style>
