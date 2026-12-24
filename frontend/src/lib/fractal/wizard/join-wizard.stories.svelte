<!-- Every step, fault and end of connecting this server under another one. -->
<script module lang="ts">
  import type { LinkInstance, LinkProcedure } from '@prusa/connect-ui/data';
  import { defineMeta } from '@storybook/addon-svelte-csf';

  import WizardStory from '../../../../test/story/fractal-wizard.svelte';
  import { device } from '../../../test/devices';
  import {
    ABOVE_FINGERPRINT,
    INSTALL,
    setupLinkOf,
  } from '../../../test/fractal-samples';
  import { type Handler, json, problem } from '../../../test/stub';
  import type { ParentAccess } from './access';
  import type { JoinFlow } from './join-flow.svelte';
  import JoinWizard from './join-wizard.svelte';

  const { Story } = defineMeta({
    title: 'Parts/Fractal/Join Wizard',
    component: JoinWizard,
  });

  type Uplink = NonNullable<LinkInstance['uplink']>;

  const checked = json(
    200,
    setupLinkOf({ parent_fingerprint: ABOVE_FINGERPRINT }),
  );
  /** The dry run passes, and the link then stands at the given step. */
  const endsAt =
    (
      step: LinkProcedure['step'],
      uplink: Uplink,
      { reason, refusal }: Pick<LinkProcedure, 'reason' | 'refusal'> = {},
    ): Handler =>
    ({ query }) =>
      query === 'dry_run=true'
        ? checked
        : json(
            200,
            setupLinkOf(
              {
                step,
                ...(reason === undefined ? {} : { reason }),
                ...(refusal === undefined ? {} : { refusal }),
              },
              { uplink },
            ),
          );
  const hasPlace: Handler = ({ body }) =>
    body?.includes('replace_place') === true
      ? checked
      : problem(409, 'core.resource/LINK_HAS_PLACE', { place: 'praha/brno' });

  const fill = ({ join }: { join: JoinFlow }): JoinFlow => {
    join.draft.address = 'hq.example.com';
    join.draft.name = 'brno';

    return join;
  };
  const misname = (flows: { join: JoinFlow }): Promise<void> => {
    fill(flows).draft.name = 'Brno 2';

    return Promise.resolve();
  };
  const look = async (flows: { join: JoinFlow }) => {
    await fill(flows).next();
  };
  const differ = async (flows: { join: JoinFlow }) => {
    await look(flows);
    flows.join.draft.fingerprints = 'differ';
  };
  const withoutEncryption = async (flows: { join: JoinFlow }) => {
    const { encryption } = fill(flows).draft;
    encryption.choice = 'off';
    encryption.cleartextAccepted = true;
    await flows.join.next();
  };
  const toAccess =
    (access: ParentAccess = 'view') =>
    async (flows: { join: JoinFlow }) => {
      await look(flows);
      flows.join.draft.fingerprints = 'same';
      await flows.join.next();
      flows.join.draft.access = access;
    };
  const send = async (flows: { join: JoinFlow }) => {
    await toAccess()(flows);
    await flows.join.next();
  };

  const overTheLimit = async (flows: { join: JoinFlow }) => {
    await toAccess('selected')(flows);
    flows.join.draft.devices = Array.from(
      { length: 1001 },
      (_, at) => `p${String(at)}`,
    );
  };

  const twoTicked = async (flows: { join: JoinFlow }) => {
    await toAccess('selected')(flows);
    flows.join.draft.devices = ['p0', 'p1'];
  };

  const PRINTERS = Array.from({ length: 400 }, (_, at) =>
    device({
      id: `p${String(at)}`,
      name: `CORE One ${String(at + 1).padStart(3, '0')}`,
      serial: `SN-${String(at)}`,
      actions: ['observe', 'operate', 'administer'],
    }),
  );

  /** Only a check that names the port 17422 for messages passes. */
  const otherPorts: Handler = ({ body }) =>
    body?.includes('"messages_port":17422') === true
      ? checked
      : FAULTS.portUnreachable;
  const enterPort = (port: string) => async (flows: { join: JoinFlow }) => {
    await look(flows);
    flows.join.draft.ports.messages = port;
    flows.join.setup.dismiss();
  };
  const tryPort = (port: string) => async (flows: { join: JoinFlow }) => {
    await enterPort(port)(flows);
    await flows.join.next();
  };

  // Every fault the check of the address answers, with its parameters.
  const FAULTS = {
    addressUnknown: problem(409, 'core.resource/LINK_ADDRESS_UNKNOWN'),
    portRefused: problem(409, 'core.resource/LINK_PORT_REFUSED'),
    noAnswer: problem(409, 'core.resource/LINK_NO_ANSWER'),
    portUnreachable: problem(422, 'core.resource/LINK_PORT_UNREACHABLE', {
      port: 'messages',
      address: 'hq.example.com:7422',
    }),
    notFractal: problem(409, 'core.resource/LINK_NOT_FRACTAL'),
    mismatch: problem(409, 'core.resource/LINK_CERTIFICATE_MISMATCH', {
      found: 'fractal.example.com, 10.20.0.2',
    }),
    notPresented: problem(409, 'core.resource/LINK_AUTHORITY_NOT_PRESENTED'),
    notTrusted: problem(409, 'core.resource/LINK_AUTHORITY_NOT_TRUSTED', {
      found: ABOVE_FINGERPRINT,
    }),
    differs: problem(409, 'core.resource/LINK_ENCRYPTION_DIFFERS'),
    below: problem(409, 'core.resource/LINK_HAS_SERVERS_BELOW', {
      servers: 'lab, workshop',
    }),
    invalid: problem(400, 'core.validation/REQUEST_INVALID', {
      location: 'body.name',
      reason: 'expected letters, digits, hyphens and underscores',
    }),
  };
</script>

<Story name="Address" asChild>
  <WizardStory act="join" answer={checked} />
</Story>

<Story name="Name Not Allowed" asChild>
  <WizardStory act="join" answer={checked} walk={misname} />
</Story>

<Story name="Has A Place" asChild>
  <WizardStory
    act="join"
    link={setupLinkOf()}
    answer={hasPlace}
    walk={toAccess()}
  />
</Story>

<Story name="Compare The Fingerprint" asChild>
  <WizardStory act="join" answer={checked} walk={look} />
</Story>

<Story name="Fingerprints Differ" asChild>
  <WizardStory act="join" answer={checked} walk={differ} />
</Story>

<Story name="Nothing To Compare" asChild>
  <WizardStory act="join" answer={checked} walk={withoutEncryption} />
</Story>

<Story name="Already Connected" asChild>
  <WizardStory
    act="join"
    link={setupLinkOf(
      { step: 'connected' },
      { uplink: { state: 'connected' } },
    )}
    answer={checked}
  />
</Story>

<Story name="No Fingerprint" asChild>
  <WizardStory act="join" answer={json(200, setupLinkOf())} walk={look} />
</Story>

<Story name="Access" asChild>
  <WizardStory act="join" answer={checked} walk={toAccess()} />
</Story>

<!-- The server has no extension yet. -->
<Story name="Access Before The Install" asChild>
  <WizardStory
    act="join"
    answer={json(
      200,
      setupLinkOf({ parent_fingerprint: ABOVE_FINGERPRINT, install: INSTALL }),
    )}
    walk={toAccess()}
  />
</Story>

<!-- The settings hold a command_principal the join removes. -->
<Story name="Access Removes A Setting" asChild>
  <WizardStory
    act="join"
    answer={json(
      200,
      setupLinkOf({
        parent_fingerprint: ABOVE_FINGERPRINT,
        resets: ['command_principal'],
      }),
    )}
    walk={toAccess()}
  />
</Story>

<Story name="Selected Printers" asChild>
  <WizardStory
    act="join"
    link={setupLinkOf()}
    answer={checked}
    printers={PRINTERS}
    walk={toAccess('selected')}
  />
</Story>

<Story
  name="Selected Printers Hidden By The Search"
  play={async ({ canvas, userEvent }) => {
    await userEvent.type(await canvas.findByRole('searchbox'), 'CORE One 002');
  }}
>
  <WizardStory
    act="join"
    link={setupLinkOf()}
    answer={checked}
    printers={PRINTERS}
    walk={twoTicked}
  />
</Story>

<Story name="Too Many Printers" asChild>
  <WizardStory
    act="join"
    answer={checked}
    printers={PRINTERS}
    walk={overTheLimit}
  />
</Story>

<Story name="No Printers" asChild>
  <WizardStory act="join" answer={checked} walk={toAccess('selected')} />
</Story>

<Story name="Printers Loading" asChild>
  <WizardStory
    act="join"
    answer={checked}
    printersLoaded={false}
    walk={toAccess('selected')}
  />
</Story>

<Story name="Printers Failed" asChild>
  <WizardStory
    act="join"
    answer={checked}
    printersLoaded={false}
    printersFault={new Error('no answer')}
    walk={toAccess('selected')}
  />
</Story>

<Story name="Connecting" asChild>
  <WizardStory
    act="join"
    answer={endsAt('joining', { state: 'joining' })}
    walk={send}
  />
</Story>

<Story name="Connecting With A Reason" asChild>
  <WizardStory
    act="join"
    answer={endsAt(
      'joining',
      { state: 'denied' },
      { reason: 'the server above has no free place', refusal: 'unavailable' },
    )}
    walk={send}
  />
</Story>

<Story name="Waiting For Approval" asChild>
  <WizardStory
    act="join"
    answer={endsAt(
      'waiting_for_approval',
      { state: 'denied' },
      { refusal: 'waiting' },
    )}
    walk={send}
  />
</Story>

<Story name="Connected" asChild>
  <WizardStory
    act="join"
    answer={endsAt('connected', { state: 'connected' })}
    walk={send}
  />
</Story>

<Story name="Refused" asChild>
  <WizardStory
    act="join"
    answer={endsAt(
      'refused',
      { state: 'denied' },
      { reason: 'the name brno is taken', refusal: 'collision' },
    )}
    walk={send}
  />
</Story>

<Story name="Unreachable" asChild>
  <WizardStory
    act="join"
    answer={endsAt(
      'unreachable',
      { state: 'joining' },
      { reason: 'dial tcp 10.20.0.2:4222: i/o timeout' },
    )}
    walk={send}
  />
</Story>

<Story name="Address Unknown" asChild>
  <WizardStory act="join" answer={FAULTS.addressUnknown} walk={look} />
</Story>

<Story name="Port Refused" asChild>
  <WizardStory act="join" answer={FAULTS.portRefused} walk={look} />
</Story>

<Story name="No Answer" asChild>
  <WizardStory act="join" answer={FAULTS.noAnswer} walk={look} />
</Story>

<Story name="Port Unreachable" asChild>
  <WizardStory act="join" answer={FAULTS.portUnreachable} walk={look} />
</Story>

<Story name="Other Ports Entered" asChild>
  <WizardStory act="join" answer={otherPorts} walk={enterPort('17422')} />
</Story>

<Story name="Other Ports Work" asChild>
  <WizardStory act="join" answer={otherPorts} walk={tryPort('17422')} />
</Story>

<Story name="Port Out Of Range" asChild>
  <WizardStory act="join" answer={otherPorts} walk={enterPort('70000')} />
</Story>

<Story name="Other Port Unreachable" asChild>
  <WizardStory act="join" answer={otherPorts} walk={tryPort('27422')} />
</Story>

<Story name="Not A Fractal Server" asChild>
  <WizardStory act="join" answer={FAULTS.notFractal} walk={look} />
</Story>

<Story name="Certificate Mismatch" asChild>
  <WizardStory act="join" answer={FAULTS.mismatch} walk={look} />
</Story>

<Story name="Authority Not Presented" asChild>
  <WizardStory act="join" answer={FAULTS.notPresented} walk={look} />
</Story>

<Story name="Authority Not Trusted" asChild>
  <WizardStory act="join" answer={FAULTS.notTrusted} walk={look} />
</Story>

<Story name="Encryption Differs" asChild>
  <WizardStory act="join" answer={FAULTS.differs} walk={look} />
</Story>

<Story name="Servers Below" asChild>
  <WizardStory act="join" answer={FAULTS.below} walk={look} />
</Story>

<Story name="Request Invalid" asChild>
  <WizardStory act="join" answer={FAULTS.invalid} walk={look} />
</Story>
