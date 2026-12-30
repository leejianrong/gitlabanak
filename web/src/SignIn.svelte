<script lang="ts">
  import { session } from "./session.svelte";

  let username = $state("");
  let password = $state("");
  let error = $state("");
  let busy = $state(false);

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    busy = true;
    error = "";
    try {
      await session.login(username, password);
    } catch (err) {
      error = err instanceof Error ? err.message : String(err);
    } finally {
      busy = false;
    }
  }
</script>

<main class="narrow">
  <h1>Sign in</h1>
  <form onsubmit={submit}>
    <label>Username <input bind:value={username} autocomplete="username" required /></label>
    <label>Password <input type="password" bind:value={password} autocomplete="current-password" required /></label>
    {#if error}<p role="alert" class="error">{error}</p>{/if}
    <button disabled={busy}>Sign in</button>
  </form>
</main>

<style>
  .narrow {
    max-width: 22rem;
    margin: 4rem auto;
    padding: 0 1rem;
  }
  form {
    display: grid;
    gap: 0.75rem;
  }
  label {
    display: grid;
    gap: 0.25rem;
  }
  input {
    font: inherit;
    padding: 0.4rem 0.5rem;
  }
  .error {
    margin: 0;
    color: #b42318;
  }
</style>
