import type {ReactNode} from "react";

export function EmptyCard({
  title,
  message,
  action,
  role = "status",
  className,
}: {
  title?: ReactNode | undefined;
  message: ReactNode;
  action?: ReactNode | undefined;
  role?: "status" | undefined;
  className?: string | undefined;
}) {
  const classes = ["gul-empty-card", "cockpit-empty-card", className].filter(Boolean).join(" ");
  return <div className={classes} role={role}>
    {title && <p className="gul-empty-card__title">{title}</p>}
    <p className="gul-empty-card__message">{message}</p>
    {action && <div className="gul-empty-card__action">{action}</div>}
  </div>;
}
