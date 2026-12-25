<!--
  The two ports of the other server a join also needs (ADR-20261222-ayn rule
  31). Almost every server uses the same numbers, so the step shows them once
  the check could not reach one.
-->
<script lang="ts">
  import { translateFor } from '@prusa/connect-ui/i18n';
  import { Field, Input } from '@prusa/connect-ui/primitives';

  import { APP_NAMESPACE } from '../../i18n';
  import { JOIN_PORTS, type JoinFlow, type JoinPort } from './join-flow.svelte';
  import { portOf } from './ports';
  import { refusedFieldOf } from './setup-fault';

  const { flow }: { flow: JoinFlow } = $props();

  const t = translateFor(APP_NAMESPACE);
  const KEY = 'app.fractal.network';
  const id = $props.id();

  const errorOf = (name: JoinPort): string => {
    if (
      portOf(flow.draft.ports[name]) === undefined ||
      refusedFieldOf(flow.setup.fault) === `${name}_port`
    ) {
      return t(`${KEY}.wizard.join.ports.range`);
    }

    return flow.failedPort === name ? t(`${KEY}.wizard.join.ports.failed`) : '';
  };
</script>

<div role="group" aria-labelledby={id} class="flex flex-col gap-4">
  <div class="flex flex-col gap-1">
    <h3 {id} class="text-sm font-medium">
      {t(`${KEY}.wizard.join.ports.title`)}
    </h3>
    <p class="text-sm text-muted-foreground">
      {t(`${KEY}.wizard.join.ports.note`)}
    </p>
  </div>
  {#each JOIN_PORTS as name (name)}
    <Field
      label={t(`${KEY}.port.${name}`)}
      error={errorOf(name)}
      control={Input}
      controlProps={{
        type: 'number',
        inputmode: 'numeric',
        min: 1,
        max: 65_535,
        value: flow.draft.ports[name],
        oninput: (event: Event & { currentTarget: HTMLInputElement }) => {
          flow.draft.ports[name] = event.currentTarget.value;
          flow.setup.dismiss();
        },
      }}
    />
  {/each}
</div>
