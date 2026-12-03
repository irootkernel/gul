export type LibraryFeatures = Partial<Record<"search" | "annotations", boolean>>;

export type ConsolePage<T> = {items: T[]; next_cursor: string | null};
export type ConsolePosition = {page_path: string | null; page_query: string; page_fragment: string; opened: boolean};
export type ConsoleCAS<T> = {value: T} & (
  {exists: true; etag: string; revision: number | string} |
  {exists: false; etag: null; revision: null; required_precondition: "if_none_match_star"}
);
export type ConsoleJob = {job_id: string; kind: string; state: string; cancel_requested?: boolean};
export type ConsoleNote = {
  annotation_id: string; document_id: string; body: string | null; selected_text: string | null;
  anchor?: {version_id: string};
  editability: "editable" | "protected"; revision: number; etag: string;
};
