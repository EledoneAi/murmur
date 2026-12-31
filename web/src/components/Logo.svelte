<script lang="ts">
  // The m: one thought, ╭─┬─╮, with three agents hanging from it.
  let { size = 22 }: { size?: number } = $props()
</script>

<svg width={size} height={size * 0.8} viewBox="0 0 30 24" role="img" aria-label="murmur" class="block shrink-0">
  <path d="M3 14 V8 Q3 3.5 7.5 3.5 H22.5 Q27 3.5 27 8 V14 M15 3.5 V14" fill="none" stroke="currentColor" stroke-width="2.2"
    stroke-linecap="round" />
  {#each [3, 15, 27] as cx}
    <circle {cx} cy="19.5" r="3.1" class="fill-current" />
  {/each}
</svg>
