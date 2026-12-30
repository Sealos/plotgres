import { Badge } from "../ui";
import type { Check } from "./types";
import { stateNames, stateTones } from "./words";

/** `isPaused` is for where nothing else says that the state is not looked at any more. */
export const StateBadge = ({ state, isPaused = false }: { state: Check["state"] | null; isPaused?: boolean }) =>
  isPaused ? (
    <Badge>Paused</Badge>
  ) : state === null ? (
    <Badge>Not checked yet</Badge>
  ) : (
    <Badge tone={stateTones[state]}>{stateNames[state]}</Badge>
  );
