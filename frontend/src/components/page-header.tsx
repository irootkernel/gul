import type {ReactNode} from "react";

export function PageHeader({
  kicker,
  title,
  subtitle,
  meta,
  actions,
  headingLevel = 1,
  className,
}: {
  kicker?: string | undefined;
  title: ReactNode;
  subtitle?: ReactNode | undefined;
  meta?: ReactNode | undefined;
  actions?: ReactNode | undefined;
  headingLevel?: 1 | 2 | undefined;
  className?: string | undefined;
}) {
  const Heading = headingLevel === 2 ? "h2" : "h1";
  const classes = ["gul-page-header", className].filter(Boolean).join(" ");
  return <header className={classes}>
    <div className="gul-page-header__main">
      {kicker && <p className="gul-page-header__kicker">{kicker}</p>}
      <Heading className="gul-page-header__title">{title}</Heading>
      {subtitle && <p className="gul-page-header__subtitle">{subtitle}</p>}
      {meta && <div className="gul-page-header__meta">{meta}</div>}
    </div>
    {actions && <div className="gul-page-header__actions">{actions}</div>}
  </header>;
}
