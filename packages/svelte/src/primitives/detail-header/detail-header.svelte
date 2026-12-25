<!--
  The caller fills the snippets and sets no geometry. The breakpoint where the
  acts take their own line is a container query, so the header answers the room
  it is in rather than the width of the window. Below it the picture stands
  beside the name, so a short screen reaches what is under the header, and the
  lines under the name take the full width.

  It draws no trail. A detail screen reaches its parent by href or by putting
  its own listing back, and `PageTrail` already takes both.
-->
<script lang="ts">
  import ClippedName from '../clipped-name/clipped-name.svelte';
  import Skeleton from '../skeleton/skeleton.svelte';
  import type { DetailHeaderProps } from './types';

  let {
    title,
    media,
    titleAside,
    meta,
    actions,
    loading = false,
    class: className,
  }: DetailHeaderProps = $props();
</script>

<div
  data-slot="detail-header"
  class={['@container/detail-header w-full', className]}
>
  {#if loading}
    <div class="flex gap-4">
      <Skeleton class="size-16 shrink-0 @[40rem]/detail-header:size-32" />
      <div class="flex min-w-0 flex-1 flex-col gap-2">
        <Skeleton class="h-6 w-64 max-w-full" />
        <Skeleton class="h-4 w-48 max-w-full" />
        <Skeleton class="h-4 w-40 max-w-full" />
      </div>
    </div>
  {:else}
    <div
      class="flex flex-wrap items-center gap-x-2 gap-y-3 @[40rem]/detail-header:flex-nowrap @[40rem]/detail-header:items-start @[40rem]/detail-header:gap-x-4"
    >
      {#if media}
        <div class="shrink-0">{@render media()}</div>
      {/if}
      <div
        class="contents min-w-0 flex-1 flex-col gap-2 @[40rem]/detail-header:flex"
      >
        <div
          class="flex min-w-0 flex-1 items-center gap-x-2 gap-y-2 @[40rem]/detail-header:flex-none @[40rem]/detail-header:gap-x-3"
        >
          <h1 class="min-w-0 text-lg font-semibold">
            <ClippedName name={title} />
          </h1>
          {#if titleAside}{@render titleAside()}{/if}
        </div>
        {#if meta}
          <div class="flex min-w-0 basis-full flex-col gap-2">
            {@render meta()}
          </div>
        {/if}
      </div>
      {#if actions}
        <div
          class="flex basis-full flex-wrap items-center gap-2 @[40rem]/detail-header:basis-auto @[40rem]/detail-header:justify-end"
        >
          {@render actions()}
        </div>
      {/if}
    </div>
  {/if}
</div>
