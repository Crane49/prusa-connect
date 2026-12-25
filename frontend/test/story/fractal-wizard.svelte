<!--
  One wizard or dialog of the Fractal page over real stores and a core that answers
  from the story, walked to the step the story is about.
-->
<script lang="ts">
  import { Link, type LinkInstance, LinkSetup } from '@prusa/connect-ui/data';
  import type { Device } from '@prusa/connect-ui/domain';
  import { onMount, untrack } from 'svelte';

  import {
    AcceptFlow,
    AcceptWizard,
    AccessDialog,
    AccessFlow,
    JoinFlow,
    JoinWizard,
    LeaveDialog,
  } from '../../src/lib/fractal/wizard';
  import { fractalAnswers } from '../../src/test/fractal-samples';
  import {
    type Answer,
    type Handler,
    json,
    type Routes,
    stubClient,
  } from '../../src/test/stub';

  let {
    act,
    link: reading,
    answer,
    printers = [],
    printersFault,
    printersLoaded = true,
    walk,
    answers = {},
  }: {
    act: 'accept' | 'join' | 'access' | 'leave';
    /** The link before the wizard opens. Undefined while it is not installed. */
    link?: LinkInstance;
    /** What the core answers to the operation, dry or not. */
    answer: Answer | Handler;
    printers?: readonly Device[];
    printersFault?: Error;
    printersLoaded?: boolean;
    /** Fills the steps before the one the story shows. */
    walk?: (flow: {
      accept: AcceptFlow;
      join: JoinFlow;
      access: AccessFlow;
    }) => Promise<void>;
    /** What the core answers to anything else a story presses. */
    answers?: Routes;
  } = $props();

  const { client } = stubClient(
    untrack(() => ({
      ...fractalAnswers(),
      'GET /api/v1/links': json(200, {
        items: reading === undefined ? [] : [reading],
      }),
      [`POST /api/v1/links/fractal/${act}`]: answer,
      ...answers,
    })),
  );
  const link = new Link(client);
  const fleet = $derived({
    devices: printers,
    loaded: printersLoaded,
    error: printersFault,
    load: () => Promise.resolve(),
  });

  let flows = $state.raw<{
    accept: AcceptFlow;
    join: JoinFlow;
    access: AccessFlow;
    setup: LinkSetup;
  }>();
  onMount(async () => {
    await Promise.all([link.load(), link.readAccess()]);
    flows = {
      accept: new AcceptFlow(new LinkSetup(client, link), 'hq.example.com'),
      join: new JoinFlow(new LinkSetup(client, link)),
      access: new AccessFlow(new LinkSetup(client, link)),
      setup: new LinkSetup(client, link),
    };
    await walk?.(flows);
  });

  const close = (): void => undefined;
</script>

{#if flows && act === 'accept'}
  {@const { accept } = flows}
  <AcceptWizard begin={() => accept} {link} />
{:else if flows && act === 'join'}
  {@const { join } = flows}
  <JoinWizard begin={() => join} {fleet} oncancelled={close} />
{:else if flows && act === 'access'}
  <AccessDialog flow={flows.access} {fleet} onclose={close} />
{:else if flows}
  <LeaveDialog setup={flows.setup} onclose={close} onshow={close} />
{/if}
