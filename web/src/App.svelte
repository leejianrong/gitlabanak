<script lang="ts">
  import { onMount } from "svelte";
  import SignIn from "./SignIn.svelte";
  import { router } from "./router.svelte";
  import { session } from "./session.svelte";

  onMount(() => session.load());
</script>

{#if !session.ready}
  <p class="muted">Loading…</p>
{:else if !session.user}
  <SignIn />
{:else}
  <header>
    <a href="/" class="brand">GitLabAnak</a>
    <span class="grow"></span>
    <span>{session.user.username}</span>
    <button onclick={() => session.logout()}>Sign out</button>
  </header>
  <main>
    <p>You are on <code>{router.path}</code>. Screens arrive in the next stories.</p>
  </main>
{/if}

<style>
  :global(body) {
    margin: 0;
    font: 16px/1.5 system-ui, sans-serif;
    color: #1f2328;
  }
  header {
    display: flex;
    gap: 1rem;
    align-items: center;
    padding: 0.5rem 1rem;
    border-bottom: 1px solid #d0d7de;
  }
  .brand {
    font-weight: 600;
    color: inherit;
    text-decoration: none;
  }
  .grow {
    flex: 1;
  }
  main {
    padding: 1rem;
  }
  .muted {
    padding: 1rem;
    color: #59636e;
  }
</style>
