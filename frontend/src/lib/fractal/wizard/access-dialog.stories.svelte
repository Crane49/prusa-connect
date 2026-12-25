<!-- Changing what the server above may do with the printers of this one. -->
<script module lang="ts">
  import type { LinkInstance } from '@prusa/connect-ui/data';
  import { defineMeta } from '@storybook/addon-svelte-csf';

  import WizardStory from '../../../../test/story/fractal-wizard.svelte';
  import { device } from '../../../test/devices';
  import { setupLinkOf } from '../../../test/fractal-samples';
  import { json, problem } from '../../../test/stub';
  import type { ParentAccess } from './access';
  import AccessDialog from './access-dialog.svelte';
  import type { AccessFlow } from './access-flow.svelte';

  const { Story } = defineMeta({
    title: 'Parts/Fractal/Access Dialog',
    component: AccessDialog,
  });

  const joined = (
    access: ParentAccess,
    uplink: NonNullable<LinkInstance['uplink']> = { state: 'connected' },
    devices: string[] = [],
  ): LinkInstance =>
    setupLinkOf(
      { step: 'connected', parent_access: access, devices },
      { uplink },
    );
  const done = json(200, joined('all'));

  const PRINTERS = Array.from({ length: 40 }, (_, at) =>
    device({
      id: `p${String(at)}`,
      name: `CORE One ${String(at + 1).padStart(2, '0')}`,
      serial: `SN-${String(at)}`,
      actions: ['observe', 'operate', 'administer'],
    }),
  );

  const chooseAll = ({ access }: { access: AccessFlow }): Promise<void> => {
    access.draft.access = 'all';

    return Promise.resolve();
  };
  const saveAll = async (flows: { access: AccessFlow }) => {
    await chooseAll(flows);
    await flows.access.save();
  };
</script>

<Story name="Only Sees The Printers" asChild>
  <WizardStory act="access" link={joined('view')} answer={done} />
</Story>

<Story name="Controls All Printers" asChild>
  <WizardStory act="access" link={joined('all')} answer={done} />
</Story>

<Story name="Controls Selected Printers" asChild>
  <WizardStory
    act="access"
    link={joined('selected', { state: 'connected' }, ['p0', 'p2'])}
    answer={done}
    printers={PRINTERS}
  />
</Story>

<Story name="Not Connected" asChild>
  <WizardStory
    act="access"
    link={joined('view', { state: 'lost' })}
    answer={done}
    walk={chooseAll}
  />
</Story>

<Story name="Checking" asChild>
  <WizardStory
    act="access"
    link={joined('view')}
    answer={() => new Promise(() => undefined)}
    walk={saveAll}
  />
</Story>

<!-- The settings hold a command_principal the change removes. -->
<Story name="Removes A Setting" asChild>
  <WizardStory
    act="access"
    link={joined('view')}
    answer={json(
      200,
      setupLinkOf({
        step: 'connected',
        parent_access: 'all',
        resets: ['command_principal'],
      }),
    )}
    walk={saveAll}
  />
</Story>

<Story name="Not Joined" asChild>
  <WizardStory
    act="access"
    link={joined('view')}
    answer={problem(409, 'core.resource/LINK_NOT_JOINED')}
    walk={saveAll}
  />
</Story>
