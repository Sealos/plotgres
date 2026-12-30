import { Fragment } from "react";

import { numberParts } from "./numberParts";

/** A written number that breaks only where nobody misreads it. Its text, also when it is copied, stays as it is. */
export function LongNumber({ children }: { children: string }) {
  return numberParts(children).map((part, index) => (
    <Fragment key={index}>
      {index > 0 && <wbr />}
      {part}
    </Fragment>
  ));
}
