# 43. Lists that a public link does not show

Status: accepted. It changes what [26](0026-filters-and-parameters.md) says about strict lists and visitors, and what follows from it in [28](0028-public-tables.md).

## Context

A filter, or a parameter of a question, can accept only the values of its list. Such a list is strict. Whoever makes a [public link](0018-public-links.md) decides whether visitors see the lists of the filters. They are not shown unless the maker says so, because a list can have more than the cards show, such as the names of all customers.

Until now, a visitor who did not see a strict list could enter a value, and was told whether it is in the list. That is one value at a time, but it answers a question that the maker did not want to answer. The table behind the list had no mark for it.

## Decision

**If a link does not show a strict list, visitors keep the default of the filter.** Every other value is refused with the same status and the same text, before anything is looked up. So neither the answer nor its time depends on the list, and the history has no query for it.

- **It is what somebody with an account gets** who has no access to the source of a list: only the default works for them.
- **If the link shows the lists**, nothing changes. Visitors can read the list, so a refusal tells nothing new.
- **The list of a parameter counts too.** Visitors never see it, also not with a link that shows lists. It is no obstacle if the filter shows the same list, narrowed by the same values, which a filter made from the parameter does. Otherwise the parameter keeps the default of the filter. In doubt, two lists are different.
- **Only the default of the filter is accepted**, which the page shows. A visitor who enters the default of the parameter is refused as with any other value.
- **It holds for lists that are written by hand as well.** The maker did not show them either.
- **The page says it.** The filter is there with its value, and has no field. A value for it in the address is ignored. If the filter acts on several cards and only some of them refuse other values, it keeps its field, and these cards say that it cannot be changed for them.
- **The dialog for sharing names the filters** that visitors could not change, for the whole dashboard or the chosen card. The server finds them, because a list of a parameter counts too.
- Without a default, a card that needs a value shows nothing but the reason. The dialog says so before the link is made. Give the filter a default, or show the lists.

**Dashboards in other sites are different.** For an [embed](0040-signed-embedding.md), no strict list is asked at all, neither that of a filter nor that of a parameter. An open filter takes every value, and one that is not in the list is answered like any other: with the rows that it has among those of the signed values. So visitors learn nothing about the list there either, and no filter is fixed. Whoever makes an embed says for each filter whether visitors can change it, and that has to stay true.

## What visitors can still learn

- **Whatever the cards show.** A filter that accepts other values than those of its list gives rows or none for each value. This is about the tables of the question, which have the mark, and not about the list.
- **That there is a strict list**, because the filter cannot be changed. Not what is in it, and not where it comes from.
- **The default**, which somebody wrote for everybody who opens the dashboard. It need not be in the list, and nothing says whether it is.

## The other way

**Such a list counts as public**, with a mark beside its table and a line in the dialog. Visitors could go on using the filter.

- It would say truly what happens, and it needs little code.
- But the maker chose not to show the list, and the link would show something of it all the same. The choice in the dialog would mean less than it says.
- A mark says that people see something of a table. Beside a table of customers it would be there for a link that shows no customer. Marks that need an explanation are soon ignored.
- A list with a few thousand possible values, such as postcodes or short codes, can be tried out in minutes within the [limits for visitors](../sharing.md#limits). "One value at a time" is no real limit.

What the chosen way costs is comfort: visitors cannot change such a filter until the maker shows its list. That is one choice in the dialog, whose meaning is then clear.

**To accept every value without a check** was the third way. The answer tells nothing then. But the author of the list said that nothing else is accepted, for example because the query is slow or wrong for other values, and strangers would be the only ones who are not held to it.

## Consequences

- A list has the mark if, and only if, visitors can see it.
- Links that were made before follow the new rule at once.
- `internal/dashboards/fixed.go` decides it, for the page and for each run. A new way to give a card a value has to ask it.
