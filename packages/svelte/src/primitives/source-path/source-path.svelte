<!--
  The server below this one that holds a printer, as the path from here down
  to it: `brno › zabovresky`. A printer of this server has no path and the
  component draws nothing, so a caller passes the path it has and never asks
  first.

  It is a line of small muted text, the face of a printer's model beside it,
  and it sits on the baseline of its text. The glyph says "server" to a person
  who sees it, and a hidden word says it to a screen reader. The whole path is
  the title, for a line cut short. Beside a model, a caller gives it `flex-1`,
  so the path takes what is left and is cut short before the model.
-->
<script lang="ts">
  import ServerIcon from '@lucide/svelte/icons/server';

  import { t } from '../../i18n';
  import { sourcePathText } from './source-path';
  import type { SourcePathProps } from './types';

  let { path, class: className }: SourcePathProps = $props();

  const text = $derived(path ? sourcePathText(path) : '');
</script>

{#if text !== ''}
  <span
    data-slot="source-path"
    title={t('primitives.sourcePath.title', { path: text })}
    class={[
      'inline-flex min-w-0 items-baseline gap-1 text-xs text-muted-foreground',
      className,
    ]}
  >
    <ServerIcon aria-hidden="true" class="size-3 shrink-0 self-center" />
    <span class="sr-only">{t('primitives.sourcePath.label')}</span>
    <span data-part="source-path-text" class="truncate">{text}</span>
  </span>
{/if}
