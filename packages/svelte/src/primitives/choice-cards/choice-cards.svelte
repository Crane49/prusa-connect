<!--
  One choice out of a few, each a card with a title and a sentence. The whole
  card is the label, so a click anywhere on it picks the option.
-->
<script lang="ts" generics="Value extends string">
  import Badge from '../badge/badge.svelte';
  import RadioGroup from '../radio-group/radio-group.svelte';
  import RadioGroupItem from '../radio-group/radio-group-item.svelte';
  import type { ChoiceCardsProps, ChoiceOption } from './types';

  let { label, value, options, onchange }: ChoiceCardsProps<Value> = $props();

  const id = $props.id();

  const describedBy = (option: ChoiceOption<Value>): string | undefined => {
    const parts = (['badge', 'note'] as const)
      .filter((part) => option[part] !== undefined)
      .map((part) => `${id}-${option.value}-${part}`);

    return parts.length === 0 ? undefined : parts.join(' ');
  };
</script>

<RadioGroup
  class="grid gap-3"
  value={value ?? ''}
  aria-label={label}
  onValueChange={(next: string) => {
    const picked = options.find((option) => option.value === next);
    if (picked !== undefined) onchange(picked.value);
  }}
>
  {#each options as option (option.value)}
    {@const checked = option.value === value}
    <label
      for={`${id}-${option.value}`}
      data-part="choice"
      data-checked={checked}
      class={[
        'flex cursor-pointer items-start gap-4 rounded-md border p-4 transition-colors motion-reduce:transition-none',
        checked
          ? 'border-control-on bg-selected/10 ring-1 ring-control-on'
          : 'border-border hover:border-primary/60 hover:bg-accent',
      ]}
    >
      <RadioGroupItem
        value={option.value}
        id={`${id}-${option.value}`}
        aria-labelledby={`${id}-${option.value}-title`}
        aria-describedby={describedBy(option)}
        class="mt-1"
      />
      {#if option.icon !== undefined}
        {@const Icon = option.icon}
        <span
          class={[
            'flex size-10 shrink-0 items-center justify-center rounded-md',
            checked
              ? 'bg-primary text-primary-foreground'
              : 'bg-muted text-muted-foreground',
          ]}
        >
          <Icon class="size-5" aria-hidden="true" />
        </span>
      {/if}
      <span class="flex min-w-0 flex-col gap-1">
        <span class="flex flex-wrap items-center gap-2 font-medium">
          <span id={`${id}-${option.value}-title`}>{option.title}</span>
          {#if option.badge !== undefined}
            <Badge id={`${id}-${option.value}-badge`} variant="secondary">
              {option.badge}
            </Badge>
          {/if}
        </span>
        {#if option.note !== undefined}
          <span
            id={`${id}-${option.value}-note`}
            class="text-sm text-muted-foreground"
          >
            {option.note}
          </span>
        {/if}
      </span>
    </label>
  {/each}
</RadioGroup>
