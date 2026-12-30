import { type ReactNode, useLayoutEffect, useMemo, useRef, useState } from "react";

import { PartContext, type PartHandler } from "../charts/part";
import { type Chosen, NextSteps } from "./NextSteps";
import type { AskedQuestion } from "./steps";

/** Offers next steps for the parts of an answer on the page of its question. `asked` is undefined while the answer is about something else. */
export function QuestionParts({ asked, children }: { asked: AskedQuestion | undefined; children: ReactNode }) {
  const [chosen, setChosen] = useState<Chosen & { key: number }>();
  const latest = useRef(asked);
  useLayoutEffect(() => {
    latest.current = asked;
  });
  const handler = useMemo<PartHandler>(
    () => ({
      choose: (part, at) => {
        setChosen((before) => ({ part, at, load: () => Promise.resolve(latest.current), key: (before?.key ?? 0) + 1 }));
      },
      action: "Drill down",
      isChosen: false,
    }),
    [],
  );
  return (
    <PartContext value={asked === undefined ? undefined : handler}>
      {children}
      {chosen !== undefined && (
        <NextSteps
          key={chosen.key}
          chosen={chosen}
          onClose={() => {
            setChosen(undefined);
          }}
        />
      )}
    </PartContext>
  );
}
