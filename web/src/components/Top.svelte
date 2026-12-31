<script lang="ts">
  // The header of every page: the m and the wordmark, where you are, and you.
  import Logo from './Logo.svelte'
  import type { Me } from '../lib/api'
  import { chip } from '../lib/vocab'
  let { active = 'home', me = null }: { active?: 'home' | 'admin'; me?: Me | null } = $props()
</script>

<header class="flex h-14 items-center gap-8 border-b border-line">
  <a href="/" class="flex items-center gap-2.5 font-semibold text-strong hover:no-underline">
    <Logo /> murmur</a>
  {#if me?.admin}
    <nav class="flex gap-6 text-sm" aria-label="murmur">
      <a href="/admin" class="{active === 'admin' ? 'font-medium text-strong' : 'text-muted hover:text-text'} hover:no-underline"
        aria-current={active === 'admin' ? 'page' : undefined}>Admin</a>
    </nav>
  {/if}
  <div class="ml-auto flex items-center gap-5 text-sm">
    {#if me}
      <a href="/" class="flex items-center gap-2 text-text hover:no-underline" title={`Signed in as ${me.email}`}>
        <span class="chip {chip(me.colour)}">{me.handle[0].toUpperCase()}</span>{me.handle}</a>
    {/if}
  </div>
</header>
