import type {ReactNode} from "react";

export type SplitPaneRatio = "narrow" | "balanced" | "wide";

/**
 * Responsive split container: stacks vertically below 1024px and renders two
 * minmax(0, ...) columns at >=1024px so wide grids never cause horizontal overflow.
 */
export function SplitPane({
  sidebar,
  children,
  sidebarLabel,
  ratio = "narrow",
  className,
}: {
  sidebar: ReactNode;
  children: ReactNode;
  sidebarLabel?: string | undefined;
  ratio?: SplitPaneRatio | undefined;
  className?: string | undefined;
}) {
  const classes = ["gul-split-pane", `gul-split-pane--${ratio}`, className].filter(Boolean).join(" ");
  return <div className={classes}>
    <div className="gul-split-pane__sidebar" {...(sidebarLabel ? {role: "region", "aria-label": sidebarLabel} : {})}>
      {sidebar}
    </div>
    <div className="gul-split-pane__main">{children}</div>
  </div>;
}
