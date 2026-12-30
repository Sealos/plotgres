import type { Parameter } from "../api/types";
import type { ParameterDeclaration } from "../sql/parameters";
import { toSeveral } from "../sql/several";

/** A parameter as the editor has it. It is not in draft.ts, which needs all that knows charts, because the list of questions shows it too. */
export const toDeclaration = ({ name, label, type, required, choices, ...rest }: Parameter): ParameterDeclaration => ({
  name,
  label,
  type,
  ...toSeveral(rest),
  required,
  ...(choices === undefined ? {} : { choices }),
});
