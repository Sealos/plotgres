import type { AccessLevel, GroupGrant, GroupProblem, ProviderGroup } from "../api/types";
import { useSignInMethods } from "../session/useSignInMethods";

/** The names of the sign-in providers by their identifier. One that is not configured any more has only that. */
export function useProviderName(): (id: string) => string {
  const providers = useSignInMethods().methods?.providers;
  return (id) => providers?.find((provider) => provider.id === id)?.name ?? id;
}

/** Such as “Data Team” at Example Inc. The name is text of the provider. */
export const describeGroup = ({ group, provider }: ProviderGroup, nameOf: (id: string) => string) => `“${group}” at ${nameOf(provider)}`;

/** Why the groups of a person could not be read, as the end of a sentence. */
const problems: Record<GroupProblem, string> = {
  unreadable: "what it sent is not a list of names",
  too_many: "there are too many",
  not_sent: "it says only that there are some, usually because there are too many",
  outdated: "its answer is older than an earlier one, so its clock may be wrong, or somebody held the answer back",
  not_answered: "it did not answer when Plotgres asked for them",
};

/** A newer server can know another reason. */
export const describeProblem = (problem: string) => (problems as Record<string, string>)[problem] ?? problem;

const order: readonly AccessLevel[] = ["none", "view", "explore", "sql"];

/** The groups that decide the access, because they give more than everything else. */
export function deciding(groups: readonly GroupGrant[], otherwise: AccessLevel): readonly GroupGrant[] {
  const highest = Math.max(order.indexOf(otherwise), ...groups.map(({ access }) => order.indexOf(access)));
  return highest === order.indexOf(otherwise) ? [] : groups.filter(({ access }) => order.indexOf(access) === highest);
}
