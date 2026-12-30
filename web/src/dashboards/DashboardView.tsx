import { type CSSProperties, memo, type ReactNode } from "react";
import { Link } from "react-router";

import type { Card, Filter } from "../api/types";
import { MapMemoryContext } from "../charts/mapMemory";
import { ShownContext, type ShownMemory } from "../charts/shown";
import { CardClicks, type FilterChange } from "../deeper/CardClicks";
import type { ParameterInput } from "../sql/parameters";
import { IconButton } from "../ui";
import { CardFrame, nameOf, titleOf, withAnswer } from "./CardFrame";
import styles from "./DashboardView.module.css";
import { addressOfQuestion } from "./filters";
import { gap, gridColumns, rowHeight } from "./grid";
import type { CardRun } from "./useCardRuns";

interface DashboardViewProps {
  cards: readonly Card[];
  runs: ReadonlyMap<string, CardRun>;
  filters: readonly Filter[];
  /** Of the filters. A question opens with those of its card. */
  values: ParameterInput;
  /** What to say on cards that a filter leaves out, see describeUnfiltered. */
  unfiltered?: ReadonlyMap<string, string>;
  /** See Dashboard. */
  ask?: readonly string[] | undefined;
  /** Runs a card whose result can be stored. */
  onRunNow?: ((key: string) => void) | undefined;
  /** Remembers what people chose for the cards on the screen, such as where they moved a map, by the id of the card. */
  shown?: ((key: string) => ShownMemory) | undefined;
  /** That of the dashboard. */
  folderId: string;
  /** Sets the filters that somebody clicked, see CardClicks. Without it, a click does nothing. */
  onFilter?: ((values: FilterChange) => "set" | "removed") | undefined;
}

const gridStyle = {
  "--columns": gridColumns,
  "--row": `${String(rowHeight)}px`,
  "--gap": `${String(gap)}px`,
} as CSSProperties;

/** The cards at their places. On phones one below the other, in reading order. */
export function DashboardView({
  cards,
  runs,
  filters,
  values,
  unfiltered,
  ask,
  onRunNow,
  shown,
  folderId,
  onFilter,
}: DashboardViewProps) {
  const inOrder = [...cards].sort((a, b) => a.y - b.y || a.x - b.x);
  // Next to stored ones, it matters which are not.
  const isMixed = cards.some(({ id }) => runs.get(id)?.stored !== undefined);
  return (
    <div className={styles.grid} style={gridStyle}>
      {inOrder.map((card) => (
        <PlacedCard
          key={card.id}
          saved={card}
          run={runs.get(card.id)}
          showsAge={isMixed}
          filters={filters}
          values={values}
          unfiltered={unfiltered?.get(card.id)}
          ask={ask}
          onRunNow={onRunNow}
          shown={shown}
          folderId={folderId}
          onFilter={onFilter}
        />
      ))}
    </div>
  );
}

interface PlacedCardProps extends Omit<DashboardViewProps, "cards" | "runs" | "unfiltered"> {
  saved: Card;
  run: CardRun | undefined;
  showsAge: boolean;
  unfiltered: string | undefined;
}

/** One card. An answer changes the runs of the dashboard, and only the card that got it is drawn again. */
const PlacedCard = memo(function PlacedCard({
  saved,
  run,
  showsAge,
  filters,
  values,
  unfiltered,
  ask,
  onRunNow,
  shown,
  folderId,
  onFilter,
}: PlacedCardProps) {
  const card = withAnswer(saved, run);
  const memory = shown?.(card.id);
  return (
    <div
      className={styles.place}
      data-kind={card.kind}
      data-card={card.id}
      style={{ "--x": card.x + 1, "--y": card.y + 1, "--width": card.width, "--height": card.height } as CSSProperties}
    >
      <ShownContext value={memory}>
        <MapMemoryContext value={memory?.map}>
          <Clickable card={card} run={run} folderId={folderId} onFilter={onFilter}>
            <CardFrame
              card={card}
              run={run}
              showsAge={showsAge}
              height={card.height}
              unfiltered={unfiltered}
              ask={ask}
              actions={
                card.question?.scheduled === true ? (
                  <IconButton
                    icon="refresh"
                    label={`Run ${nameOf(card)} now`}
                    pending={run?.refreshing === true}
                    onClick={() => {
                      onRunNow?.(card.id);
                    }}
                  />
                ) : undefined
              }
              heading={
                card.question === undefined ? undefined : (
                  <Link to={addressOfQuestion(card, values, filters)}>{titleOf(card)}</Link>
                )
              }
            />
          </Clickable>
        </MapMemoryContext>
      </ShownContext>
    </div>
  );
});

function Clickable({
  onFilter,
  children,
  ...props
}: {
  card: Card;
  run: CardRun | undefined;
  folderId: string;
  onFilter: DashboardViewProps["onFilter"];
  children: ReactNode;
}) {
  return onFilter === undefined || props.card.question === undefined ? (
    children
  ) : (
    <CardClicks {...props} onFilter={onFilter}>
      {children}
    </CardClicks>
  );
}
