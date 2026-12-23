import { useState } from "react";
import { useSearchParams } from "react-router";

import type { Question } from "../api/types";
import { valuesIn } from "../dashboards/filters";
import type { ParameterInput } from "../sql/parameters";

/** The values with which a saved question opens: those in the address, such as from the filters of a dashboard. */
export function useGivenValues(question: Question | undefined): ParameterInput {
  const [address] = useSearchParams();
  const [given] = useState(() => valuesIn(address, question?.parameters ?? []));
  return given;
}
