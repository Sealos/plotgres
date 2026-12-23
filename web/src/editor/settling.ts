import { createContext, useEffect, useMemo, useRef } from "react";

import type { ParameterInput } from "../sql/parameters";
import { useToast } from "../ui";

/** What a field says once everything in it counts. */
export interface Settled {
  /** The values of the parameters that count. Absent for other fields. */
  values?: ParameterInput;
  /** Why it is not what somebody chose, after "Not run: ". */
  problem?: string;
  /** Called once the problem was shown, if doing the same again is then what they want. */
  accept?: () => void;
  /** Whether it was put back or left meanwhile, so that nobody waits for it any more. */
  isDropped?: boolean;
}

type Now = Settled | undefined;
/** Takes over what is typed in a field, unless `takes` is false, and waits for what is checked. */
export type Settle = (takes: boolean) => Now | Promise<Now>;

interface Fields {
  /** Both return what takes the field away again. The parameters come last, because the other fields can be inside of them. */
  addField: (settle: Settle) => () => void;
  addParameters: (settle: Settle) => () => void;
}

/** There on pages where something runs with what the fields have. */
export const SettlingContext = createContext<Fields | undefined>(undefined);

/** What waits for the fields. Of each kind, only what was asked for last happens. */
const kinds = {
  run: { refused: "Not run", again: "press Run again" },
  export: { refused: "Not exported", again: "export again" },
  save: { refused: "Not saved", again: "" },
  plan: { refused: "Not explained", again: "ask for the plan again" },
  follow: { refused: "", again: "" },
} as const;

/** Buttons that act on what the fields have, also on what is typed in a list that closes when they are pressed. */
export const takesTyped = { "data-takes-typed": "" };

const isPromise = (now: Now | Promise<Now>): now is Promise<Now> => now instanceof Promise;

/** At once if nothing has to be awaited, because a key can be followed by another one. */
function whenAll(all: readonly (Now | Promise<Now>)[], then: (all: readonly Now[]) => void) {
  if (all.some(isPromise)) {
    void Promise.all(all.map((now) => Promise.resolve(now))).then(then);
  } else {
    then(all as readonly Now[]);
  }
}

function add(all: Set<Settle>, settle: Settle) {
  all.add(settle);
  return () => { all.delete(settle); };
}

/**
 * The one way in which a page runs, exports and saves: it first takes over what is typed, and waits for lists that
 * are being checked. Without that, a query could run with the city that belongs to the country before.
 */
export function useSettling() {
  const toast = useToast();
  const [fields, parameters] = [useRef(new Set<Settle>()), useRef(new Set<Settle>())];
  /** What was taken over when a button was pressed down, before the click. */
  const early = useRef<(Now | Promise<Now>)[]>([]);
  const wanted = useRef(new Map<keyof typeof kinds, object>());
  useEffect(() => {
    const all = wanted.current;
    const onPointerDown = ({ target }: Event) => {
      const isButton = target instanceof Element && target.closest("[data-takes-typed]") !== null;
      early.current = isButton ? [...fields.current].map((settle) => settle(true)) : [];
    };
    const forget = () => { early.current = []; };
    document.addEventListener("pointerdown", onPointerDown, { capture: true });
    document.addEventListener("keydown", forget, { capture: true });
    return () => {
      document.removeEventListener("pointerdown", onPointerDown, { capture: true });
      document.removeEventListener("keydown", forget, { capture: true });
      all.clear();
    };
  }, [fields]);

  const context = useMemo((): Fields => ({
    addField: (settle) => add(fields.current, settle),
    addParameters: (settle) => add(parameters.current, settle),
  }), [fields, parameters]);

  return {
    context,
    /**
     * Calls `action` with the values that count, or says why not. The screen can have changed since, so the action has
     * to use what is there then. A `follow` takes nothing over and says nothing, because nobody asked for it.
     */
    settle: (kind: keyof typeof kinds, action: (values: ParameterInput | undefined) => void) => {
      const ticket = {};
      wanted.current.set(kind, ticket);
      const takes = kind !== "follow";
      const end = (all: readonly Now[]) => {
        if (wanted.current.get(kind) !== ticket) {
          return;
        }
        wanted.current.delete(kind);
        // What is saved has no values of parameters.
        const wrong = all.find((now) => now?.problem !== undefined && !(kind === "save" && now.values !== undefined));
        if (all.some((now) => now?.isDropped === true)) {
          return;
        }
        if (wrong?.problem === undefined) {
          action(all.find((now) => now?.values !== undefined)?.values);
        } else if (takes) {
          const { refused, again } = kinds[kind];
          toast("error", `${refused}: ${wrong.problem}${wrong.accept === undefined ? "" : ` Choose another one, or ${again} to use it all the same.`}`);
          wrong.accept?.();
        }
      };
      const first = takes ? [...early.current, ...[...fields.current].map((settle) => settle(true))] : [];
      if (takes) {
        early.current = [];
      }
      whenAll(first, (before) => {
        if (before.some((now) => now?.problem !== undefined || now?.isDropped === true)) {
          end(before);
        } else {
          whenAll([...parameters.current].map((settle) => settle(takes)), end);
        }
      });
    },
  };
}

export type Settling = ReturnType<typeof useSettling>;
