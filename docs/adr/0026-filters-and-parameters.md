# 26. Filters and parameters

Status: accepted

## Context

People who come from other tools expect filters that can be left empty, periods such as "last 7 days", several values, and lists to choose from. Parameters were single values, bound by PostgreSQL. That is what makes them safe, and it stays: no value ever becomes a part of the SQL.

## Optional parts of SQL

`[[ AND country = {{country}} ]]` is left out while one of its parameters has no value.

- The person who writes the SQL decides what is left out. Nothing is guessed from the names of columns.
- PostgreSQL itself has `[[` only in arrays of arrays, which means right after `ARRAY` or inside of other brackets. There it keeps that meaning. So every query that worked before works as it did, and no escape is needed.
- A part without a parameter, one inside of another and one that is not closed are refused with their line. They would otherwise be errors of PostgreSQL about something that the person did not write.
- The brackets become spaces, so the positions of errors stay right with little work.
- The server and the web app each have their own small parser, tested with the same table of cases.
- An empty result says so if a parameter outside of such a part was NULL, because that is the usual reason.
