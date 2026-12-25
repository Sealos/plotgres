/** Who gets what is sent. */
export interface Receiver {
  host: string;
  model: string;
}

/** What somebody asked for. The error has no message, because that can quote values of the data. */
export interface WantedHelp {
  kind: "describe" | "explain" | "correct";
  /** All that is in the editor. */
  sql: string;
  error?: { sqlstate: string; position: number };
}

/** All that is sent, as the server writes it. */
export interface Sending {
  receiver: Receiver;
  instructions: string;
  message: string;
  tables_sent: number;
  tables_total: number;
  /** Some of the names, if there are very many. */
  left_out: readonly string[];
  /** The database has more tables than Plotgres reads. */
  incomplete?: boolean;
}

/** SQL is empty if there is none. Both are only text, also if they look like links or pictures. */
export interface Proposal {
  sql: string;
  text: string;
}

/** What administrators see. */
export interface SqlHelpAnswer {
  /** null if there is no model. */
  settings: SqlHelpSettings | null;
  limits: { per_user: number; total: number; kilobytes: number; seconds: number };
  /** The names of the connections whose schema may be sent. */
  connections: readonly string[];
  /** Of the last 30 days, or fewer if they are kept for less. */
  usage: { days: number; requests: number; people: number; input_tokens: number; output_tokens: number };
}

export interface SqlHelpSettings extends Receiver {
  /** An administrator can only change what was set in the app. */
  source: "environment" | "app";
  provider: "anthropic" | "chat_completions";
  address: string;
  has_key: boolean;
}

export const sqlHelpPath = "/api/sql-help";
