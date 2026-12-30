<script lang="ts">
  import { onMount } from "svelte";
  import AdminAudit from "./AdminAudit.svelte";
  import AdminRunners from "./AdminRunners.svelte";
  import AdminUsers from "./AdminUsers.svelte";
  import CommitPage from "./CommitPage.svelte";
  import Commits from "./Commits.svelte";
  import FileView from "./FileView.svelte";
  import GroupPage from "./GroupPage.svelte";
  import Groups from "./Groups.svelte";
  import JobPage from "./JobPage.svelte";
  import PipelinePage from "./PipelinePage.svelte";
  import Pipelines from "./Pipelines.svelte";
  import MergeRequestPage from "./MergeRequestPage.svelte";
  import MergeRequests from "./MergeRequests.svelte";
  import NewProject from "./NewProject.svelte";
  import ProjectMembers from "./ProjectMembers.svelte";
  import NewMergeRequest from "./NewMergeRequest.svelte";
  import ProtectedBranches from "./ProtectedBranches.svelte";
  import ProjectPage from "./ProjectPage.svelte";
  import Projects from "./Projects.svelte";
  import RepoTree from "./RepoTree.svelte";
  import SignIn from "./SignIn.svelte";
  import Tokens from "./Tokens.svelte";
  import { match, pageTitle } from "./routes";
  import { router } from "./router.svelte";
  import { session } from "./session.svelte";

  const route = $derived(match(router.path, router.search));

  onMount(() => session.load());
  $effect(() => {
    document.title = session.user ? pageTitle(route) : "Sign in · GitLabAnak";
  });
</script>

{#if !session.ready}
  <p class="muted">Loading…</p>
{:else if !session.user}
  <SignIn />
{:else}
  <a class="skip" href="#main">Skip to content</a>
  <header>
    <a href="/" class="brand">GitLabAnak</a>
    <a href="/groups">Groups</a>
    <a href="/tokens">Tokens and keys</a>
    {#if session.user.is_admin}<a href="/admin/users">Admin</a>{/if}
    <span class="grow"></span>
    <span>{session.user.username}</span>
    <button onclick={() => session.logout()}>Sign out</button>
  </header>
  <main id="main" tabindex="-1">
    {#if route.name === "home"}
      <Projects />
    {:else if route.name === "project"}
      <ProjectPage id={route.id} />
    {:else if route.name === "tree"}
      <RepoTree id={route.id} ref={route.ref} path={route.path} />
    {:else if route.name === "blob"}
      <FileView id={route.id} ref={route.ref} path={route.path} />
    {:else if route.name === "commits"}
      <Commits id={route.id} ref={route.ref} page={route.page} />
    {:else if route.name === "commit"}
      <CommitPage id={route.id} sha={route.sha} />
    {:else if route.name === "pipelines"}
      <Pipelines id={route.id} page={route.page} />
    {:else if route.name === "pipeline"}
      <PipelinePage id={route.id} pid={route.pid} />
    {:else if route.name === "job"}
      <JobPage id={route.id} jid={route.jid} />
    {:else if route.name === "mrs"}
      <MergeRequests id={route.id} state={route.state} />
    {:else if route.name === "mr"}
      <MergeRequestPage id={route.id} iid={route.iid} />
    {:else if route.name === "newmr"}
      <NewMergeRequest id={route.id} />
    {:else if route.name === "newproject"}
      <NewProject namespace={route.namespace} />
    {:else if route.name === "groups"}
      <Groups />
    {:else if route.name === "group"}
      <GroupPage id={route.id} />
    {:else if route.name === "members"}
      <ProjectMembers id={route.id} />
    {:else if route.name === "protected"}
      <ProtectedBranches id={route.id} />
    {:else if route.name === "tokens"}
      <Tokens />
    {:else if route.name === "admin" && session.user.is_admin}
      <h1>Administration</h1>
      <p>
        <a href="/admin/users">Users</a> · <a href="/admin/runners">Runners</a> · <a href="/admin/audit">Audit log</a>
      </p>
      {#if route.page === "users"}<AdminUsers />{:else if route.page === "runners"}<AdminRunners />{:else}<AdminAudit n={route.n} />{/if}
    {:else}
      <h1>Not found</h1>
      <p><a href="/">Back to projects</a></p>
    {/if}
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
  :global(:focus-visible) {
    outline: 2px solid #0969da;
    outline-offset: 2px;
  }
  main:focus {
    outline: none;
  }
  .skip {
    position: absolute;
    left: -999px;
  }
  .skip:focus {
    left: 0.5rem;
    top: 0.5rem;
    background: #fff;
    padding: 0.25rem 0.5rem;
    z-index: 1;
  }
  :global(.muted) {
    color: #59636e;
  }
  :global(.error) {
    color: #b42318;
  }
  :global(code) {
    background: #f6f8fa;
    padding: 0.1rem 0.3rem;
    border-radius: 4px;
  }
</style>
