import type { AccessLevel, AnyGroup, GroupGrant, GroupProblem } from "../api/types";
import { cappedBy } from "../connections/access";
import { useSignInMethods } from "../session/useSignInMethods";
import type { Role } from "../shell/navigation";

/** The names of the sign-in providers by their identifier. One that is not configured any more has only that. */
export function useProviderName(): (id: string) => string {
  const providers = useSignInMethods().methods?.providers;
  return (id) => providers?.find((provider) => provider.id === id)?.name ?? id;
}

/** Such as “Data Team” at Example Inc., where the name is text of the provider, or only “Sales” if it was made here. */
export const describeGroup = ({ group, provider }: AnyGroup, nameOf: (id: string) => string) => (provider === null ? `“${group}”` : `“${group}” at ${nameOf(provider)}`);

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

/** The groups that decide the access of someone with this role, because they give more than everything else. */
export function deciding(groups: readonly GroupGrant[], otherwise: AccessLevel, role: Role): readonly GroupGrant[] {
  const rank = (level: AccessLevel) => order.indexOf(cappedBy(role, level));
  const highest = Math.max(rank(otherwise), ...groups.map(({ access }) => rank(access)));
  return highest === rank(otherwise) ? [] : groups.filter(({ access }) => rank(access) === highest);
}
