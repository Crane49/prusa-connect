// Where the map of a Fractal network puts its cards and lines
// (ADR-20261222-ayn rules 13 to 16). The sizes are those of the drawing at
// 100 %, one unit to a CSS pixel.
import type { ServerConnection } from '@prusa/connect-ui/data';

import {
  isTroubled,
  needsAttention,
  type Network,
  type NetworkServer,
} from './network';
import { type PrintersByServer, printerSummaryOf } from './printers';
import { bandOf } from './row-window';

/** A server with more servers directly below than this gets groups. */
export const GROUP_THRESHOLD = 10;

// More servers than this below one stand in a column. The servers under this
// one get the whole width of the page.
const ROW_UNDER_SELF = 6;
const ROW_FURTHER = 3;

const CARD_WIDTH = 256;
const ANCHOR_HEIGHT = 64;
/** The parts of a card, which `map-card.svelte` draws in these heights. */
export const CARD_PARTS = {
  padding: 10,
  name: 24,
  line: 20,
  chips: 26,
  footer: 40,
} as const;

const GAP = 24;
// The room for the mark of the state on the last part of a line.
const STEM = 44;
// Between two lines that run side by side.
const LANE = 10;
// Between two lines where they leave the card above them.
const PORT = 20;
const CORNER = 6;

export type MapState = ServerConnection | 'unknown';

/** What needs a person comes first in a column. */
const STATE_ORDER: readonly MapState[] = [
  'lost',
  'waiting',
  'unknown',
  'removed',
  'connected',
];

interface Box {
  readonly key: string;
  readonly x: number;
  readonly y: number;
  readonly width: number;
  readonly height: number;
  /** The key of the card above it, undefined for the topmost one. */
  readonly parent: string | undefined;
  /** Whether it stands in a column with the others under the same server. */
  readonly stacked: boolean;
}

/** The one card for every server above this one. */
export interface MapAnchorNode extends Box {
  readonly kind: 'anchor';
  /** The server directly above. */
  readonly server: NetworkServer;
  /** The names of the servers above that one, from the top. */
  readonly further: readonly string[];
}

/** Which parts a card has, so the drawing and its height agree. */
export interface CardShape {
  /** One line with the state or the problems below. */
  readonly line: boolean;
  /** The rows of printer counts. */
  readonly chips: number;
  /** The control that opens the servers below. */
  readonly footer: boolean;
}

export interface MapServerNode extends Box {
  readonly kind: 'server';
  readonly server: NetworkServer;
  readonly shape: CardShape;
  readonly open: boolean;
}

/** The servers below one that share a state and have no problem. */
export interface MapGroupNode extends Box {
  readonly kind: 'group';
  readonly above: NetworkServer;
  readonly state: MapState;
  readonly servers: number;
}

export type MapNode = MapAnchorNode | MapServerNode | MapGroupNode;

interface Point {
  readonly x: number;
  readonly y: number;
}

/** The connection to one card. It has its state from end to end. */
export interface MapEdge {
  readonly key: string;
  readonly state: MapState;
  /**
   * The lines with the same lane lie over each other up to the shorter one, and
   * they always have the same state.
   */
  readonly lane: string;
  /** An SVG path. */
  readonly path: string;
  /** Where the mark of the state is. */
  readonly mark: Point;
  readonly from: Point;
  readonly to: Point;
}

export interface MapLayout {
  readonly width: number;
  readonly height: number;
  /** Each card before the ones below it, in the order they are drawn. */
  readonly nodes: readonly MapNode[];
  readonly edges: readonly MapEdge[];
}

export interface MapOptions {
  readonly isOpen: (server: NetworkServer) => boolean;
  /** Only the servers with a problem and the way to them. */
  readonly problems: boolean;
  /** Every server in a column, for a narrow page. */
  readonly narrow: boolean;
  readonly printers: PrintersByServer | undefined;
}

type Item =
  | { readonly server: NetworkServer }
  | {
      readonly above: NetworkServer;
      readonly state: MapState;
      readonly servers: number;
    };

// Rules 14 and 15.
const itemsUnder = (parent: NetworkServer, problems: boolean): Item[] => {
  const stands = (server: NetworkServer): boolean =>
    needsAttention(server) || isTroubled(server);
  const all = parent.children;
  const alone = all.filter(stands).map((server) => ({ server }));
  if (problems) return alone;
  if (all.length <= GROUP_THRESHOLD) return all.map((server) => ({ server }));

  const rest = all.filter((server) => !stands(server));

  return [
    ...alone,
    ...STATE_ORDER.map((state) => ({
      above: parent,
      state,
      servers: rest.filter((server) => (server.state ?? 'unknown') === state)
        .length,
    })).filter(({ servers }) => servers > 0),
  ];
};

const stateOf = (item: Item): MapState =>
  'server' in item ? (item.server.state ?? 'unknown') : item.state;

/** The line under the name of a server, by what it has to say. */
export const cardLineOf = (
  server: NetworkServer,
): 'self' | 'state' | 'below' | undefined => {
  if (server.relation === 'self') return 'self';
  if (server.state !== 'connected') return 'state';

  return isTroubled(server) ? 'below' : undefined;
};

const shapeOf = (
  server: NetworkServer,
  { printers, problems }: MapOptions,
): CardShape => {
  const { total, states, lost, unread } = printerSummaryOf(server, printers);
  const away = unread > 0 || (states?.notReporting ?? 0) > 0;
  const undecided = server.state === 'waiting' || server.state === 'removed';

  return {
    line: cardLineOf(server) !== undefined,
    chips: undecided
      ? 0
      : Math.max(
          1,
          Number(Boolean(total) && Boolean(states?.read) && !lost) +
            Number(away),
        ),
    footer: !problems && server.children.length > 0,
  };
};

const heightOf = ({ line, chips, footer }: CardShape): number =>
  2 * CARD_PARTS.padding +
  CARD_PARTS.name +
  (line ? CARD_PARTS.line : 0) +
  chips * CARD_PARTS.chips +
  (footer ? CARD_PARTS.footer : 0);

const num = (value: number): string => String(Math.round(value * 10) / 10);

/** Down, sideways and down again, with round corners. */
const elbow = (from: Point, bend: number, to: Point): string => {
  const across = to.x - from.x;
  if (Math.abs(across) < 1)
    return `M${num(from.x)} ${num(from.y)}V${num(to.y)}`;
  const corner = Math.min(CORNER, Math.abs(across) / 2);
  const side = Math.sign(across) * corner;

  return [
    `M${num(from.x)} ${num(from.y)}V${num(bend - corner)}`,
    `q0 ${num(corner)} ${num(side)} ${num(corner)}`,
    `H${num(to.x - side)}`,
    `q${num(side)} 0 ${num(side)} ${num(corner)}`,
    `V${num(to.y)}`,
  ].join('');
};

/** Down and then to the start edge of a card. */
const hook = (from: Point, to: Point): string =>
  `M${num(from.x)} ${num(from.y)}V${num(to.y - CORNER)}` +
  `q0 ${num(CORNER)} ${num(CORNER)} ${num(CORNER)}H${num(to.x)}`;

/** A card with everything below it, before it has a place. */
interface Block {
  readonly width: number;
  readonly height: number;
  /** The middle of its card, from its start edge. */
  readonly centre: number;
  readonly place: (x: number, y: number) => void;
}

/** The map of the whole network, as far as its servers are open. */
export const mapLayoutOf = (
  network: Network,
  options: MapOptions,
): MapLayout => {
  const nodes: MapNode[] = [];
  const edges: MapEdge[] = [];
  const { self } = network;

  const blockOf = (
    item: Item,
    parent: string | undefined,
    column: boolean,
  ): Block => {
    const half = CARD_WIDTH / 2;
    if (!('server' in item)) {
      const height = heightOf({ line: true, chips: 0, footer: true });

      return {
        width: CARD_WIDTH,
        height,
        centre: half,
        place: (x, y) => {
          nodes.push({
            kind: 'group',
            key: `group:${item.above.key}:${item.state}`,
            ...item,
            parent,
            stacked: column,
            x,
            y,
            width: CARD_WIDTH,
            height,
          });
        },
      };
    }

    const { server } = item;
    const { key } = server;
    const shape = shapeOf(server, options);
    const cardHeight = heightOf(shape);
    const open = options.problems || options.isOpen(server);
    const items = open ? itemsUnder(server, options.problems) : [];
    const placeCard = (x: number, y: number): void => {
      nodes.push({
        kind: 'server',
        key,
        server,
        shape,
        open,
        parent,
        stacked: column,
        x,
        y,
        width: CARD_WIDTH,
        height: cardHeight,
      });
    };
    if (items.length === 0) {
      return {
        width: CARD_WIDTH,
        height: cardHeight,
        centre: half,
        place: placeCard,
      };
    }

    const most = server === self ? ROW_UNDER_SELF : ROW_FURTHER;
    if (!column && !options.narrow && items.length <= most) {
      return rowOf(key, items, cardHeight, placeCard);
    }

    return columnOf(key, items, cardHeight, placeCard);
  };

  const rowOf = (
    parent: string,
    items: readonly Item[],
    cardHeight: number,
    placeCard: (x: number, y: number) => void,
  ): Block => {
    const blocks: { item: Item; block: Block; x: number }[] = [];
    let width = 0;
    for (const item of items) {
      const block = blockOf(item, parent, false);
      const x = blocks.length === 0 ? 0 : width + GAP;
      blocks.push({ item, block, x });
      width = x + block.width;
    }
    const middles = blocks.map(({ block, x }) => x + block.centre);
    const centre = ((middles[0] ?? 0) + (middles.at(-1) ?? 0)) / 2;
    const ports = blocks.map(
      (_, at) => centre + (at - (blocks.length - 1) / 2) * PORT,
    );
    // Each line has a height of its own on the way sideways, the outer ones
    // above the inner ones, so no two of them cross.
    const goesBack = (at: number): boolean =>
      (middles[at] ?? 0) < (ports[at] ?? 0);
    const laneOf = (at: number): number =>
      goesBack(at) ? at : blocks.length - 1 - at;
    const lanes = Math.max(...blocks.map((_, at) => laneOf(at))) + 1;
    const drop = GAP / 2 + (lanes - 1) * LANE + STEM;

    return {
      width,
      height:
        cardHeight +
        drop +
        Math.max(...blocks.map(({ block }) => block.height)),
      centre,
      place: (x, y) => {
        placeCard(x + centre - CARD_WIDTH / 2, y);
        const bottom = y + cardHeight;
        const top = bottom + drop;
        blocks.forEach(({ item, block, x: offset }, at) => {
          block.place(x + offset, top);
          const from = { x: x + (ports[at] ?? 0), y: bottom };
          const to = { x: x + (middles[at] ?? 0), y: top };
          const key = keyOf(item);
          edges.push({
            key,
            state: stateOf(item),
            lane: key,
            path: elbow(from, bottom + GAP / 2 + laneOf(at) * LANE, to),
            mark: { x: to.x, y: top - STEM / 2 },
            from,
            to,
          });
        });
      },
    };
  };

  const columnOf = (
    parent: string,
    items: readonly Item[],
    cardHeight: number,
    placeCard: (x: number, y: number) => void,
  ): Block => {
    // The lines of one state share a lane. In this order the lane next to the
    // cards ends first, so no line crosses another.
    const states = STATE_ORDER.filter((state) =>
      items.some((item) => stateOf(item) === state),
    );
    const sorted = states.flatMap((state) =>
      items.filter((item) => stateOf(item) === state),
    );
    const start = GAP / 2;
    const indent = start + (states.length - 1) * LANE + STEM;
    const blocks: { item: Item; block: Block; y: number }[] = [];
    let height = cardHeight;
    for (const item of sorted) {
      const block = blockOf(item, parent, true);
      const y = height + GAP;
      blocks.push({ item, block, y });
      height = y + block.height;
    }

    return {
      width: Math.max(
        CARD_WIDTH,
        ...blocks.map(({ block }) => indent + block.width),
      ),
      height,
      centre: CARD_WIDTH / 2,
      place: (x, y) => {
        placeCard(x, y);
        for (const { item, block, y: offset } of blocks) {
          block.place(x + indent, y + offset);
          const state = stateOf(item);
          const lane = states.length - 1 - states.indexOf(state);
          const from = { x: x + start + lane * LANE, y: y + cardHeight };
          const to = {
            x: x + indent,
            y: y + offset + CARD_PARTS.padding + CARD_PARTS.name / 2,
          };
          edges.push({
            key: keyOf(item),
            state,
            lane: `${parent}:${state}`,
            path: hook(from, to),
            mark: { x: to.x - STEM / 2, y: to.y },
            from,
            to,
          });
        }
      },
    };
  };

  const block = blockOf(
    { server: self },
    network.top === self ? undefined : 'anchor',
    false,
  );
  const above = [...network.servers.values()].filter(
    ({ relation }) => relation === 'above',
  );
  const nearest = above.at(-1);
  let top = 0;
  if (nearest !== undefined) {
    const x = block.centre - CARD_WIDTH / 2;
    nodes.push({
      kind: 'anchor',
      key: 'anchor',
      server: nearest,
      further: above.slice(0, -1).map(({ name }) => name),
      parent: undefined,
      stacked: false,
      x,
      y: 0,
      width: CARD_WIDTH,
      height: ANCHOR_HEIGHT,
    });
    top = ANCHOR_HEIGHT + GAP / 2 + STEM;
    const from = { x: block.centre, y: ANCHOR_HEIGHT };
    const to = { x: block.centre, y: top };
    edges.push({
      key: self.key,
      // The connection is read on the upper of the two servers.
      state: nearest.state ?? 'unknown',
      lane: self.key,
      path: elbow(from, top, to),
      mark: { x: to.x, y: (from.y + to.y) / 2 },
      from,
      to,
    });
  }
  block.place(0, top);

  return { width: block.width, height: top + block.height, nodes, edges };
};

const keyOf = (item: Item): string =>
  'server' in item ? item.server.key : `group:${item.above.key}:${item.state}`;

/** Where an arrow key leads from a card, the way the map is drawn. */
export const neighbourOf = (
  { nodes }: MapLayout,
  key: string,
  arrow: 'ArrowUp' | 'ArrowDown' | 'ArrowLeft' | 'ArrowRight',
): string | undefined => {
  const at = nodes.findIndex((node) => node.key === key);
  const node = nodes[at];
  if (node === undefined) return undefined;
  const first = nodes.find(({ parent }) => parent === key)?.key;
  const beside = nodes.filter(({ parent }) => parent === node.parent);
  const place = beside.indexOf(node);

  if (node.stacked) {
    return {
      ArrowUp: nodes[at - 1]?.key,
      ArrowDown: nodes[at + 1]?.key,
      ArrowLeft: node.parent,
      ArrowRight: first,
    }[arrow];
  }

  return {
    ArrowUp: node.parent,
    ArrowDown: first,
    ArrowLeft: beside[place - 1]?.key,
    ArrowRight: beside[place + 1]?.key,
  }[arrow];
};

/** The visible part of the map, in the units of the drawing. */
export interface MapView {
  readonly left: number;
  readonly top: number;
  readonly width: number;
  readonly height: number;
}

/** What of a map is in the DOM. */
export interface MapWindow {
  readonly nodes: readonly MapNode[];
  readonly edges: readonly MapEdge[];
}

/**
 * The cards near the visible part of the map and the lines that lead to them
 * or pass it. The `pinned` cards are always among them: a card that leaves the
 * DOM takes the focus with it.
 */
export const mapWindowOf = (
  { nodes, edges, width, height }: MapLayout,
  view: MapView,
  pinned: readonly (string | undefined)[],
): MapWindow => {
  const across = bandOf({
    total: width,
    scrollTop: view.left,
    viewport: view.width,
  });
  const down = bandOf({
    total: height,
    scrollTop: view.top,
    viewport: view.height,
  });
  const near = nodes.filter(
    (node) =>
      pinned.includes(node.key) ||
      (node.y + node.height > down.from &&
        node.y < down.to &&
        node.x + node.width > across.from &&
        node.x < across.to),
  );
  const keys = new Set(near.map(({ key }) => key));

  // The longest line of a lane covers all the others in it.
  const passing = new Map<string, MapEdge>();
  for (const edge of edges) {
    const { from, to } = edge;
    if (
      to.y > down.from &&
      from.y < down.to &&
      Math.max(from.x, to.x) > across.from &&
      Math.min(from.x, to.x) < across.to
    ) {
      const longest = passing.get(edge.lane);
      if (longest === undefined || longest.to.y < to.y) {
        passing.set(edge.lane, edge);
      }
    }
  }

  return {
    nodes: near,
    edges: edges.filter(
      (edge) => keys.has(edge.key) || passing.get(edge.lane) === edge,
    ),
  };
};
