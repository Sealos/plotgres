/** What the files in docs/examples/charts say. vite.config.ts reads them, and docs/files.md says what they can have. */
declare module "virtual:chart-examples" {
  interface Item {
    id: string;
    name: string;
    description?: string;
  }
  interface Filter {
    name: string;
    choices?: { from: string; connection_id?: string };
  }
  export const folder: Item;
  export const questions: readonly (Item & {
    sql?: string;
    definition?: object;
    parameters?: readonly object[];
    visualization: object;
  })[];
  export const dashboards: readonly (Item & {
    filters?: readonly Filter[];
    cards: readonly {
      question: string;
      x: number;
      y: number;
      width: number;
      height: number;
      parameters?: Record<string, string>;
    }[];
  })[];
}
