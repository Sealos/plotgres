import { createContext } from "react";

import type { ParameterInput } from "../sql/parameters";

/* Apart from settling.ts, because the page of public links has the same fields and runs nothing with them. */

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

export type Now = Settled | undefined;
/** Takes over what is typed in a field, unless `takes` is false, and waits for what is checked. */
export type Settle = (takes: boolean) => Now | Promise<Now>;

export interface Fields {
  /** Both return what takes the field away again. The parameters come last, because the other fields can be inside of them. */
  addField: (settle: Settle) => () => void;
  addParameters: (settle: Settle) => () => void;
}

/** There on pages where something runs with what the fields have. */
export const SettlingContext = createContext<Fields | undefined>(undefined);
