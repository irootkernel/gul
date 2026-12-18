import {ObservedAt} from "./cockpit-observation";
import {ErrorCard} from "./components/error-card";
import {reviewsCopy as copy} from "./i18n/ko";
import {hideValue, reviewsAttr} from "./reviews-model";
import type {ContentPanel} from "./reviews-watch";
import {UntrustedText} from "./untrusted-text";

function Selected({content}: {content: ContentPanel}) {
  const selector = content.selector;
  switch (selector.kind) {
    case "finding": return <>{copy.labels.findingId}: <UntrustedText text={hideValue(selector.finding)} /></>;
    case "role": return <>{copy.labels.role}: <UntrustedText text={hideValue(selector.role)} /></>;
    case "requirement": return <>{copy.labels.requirements}: <UntrustedText text={hideValue(selector.requirement)} /></>;
  }
}

/**
 * Mac-local finding or report text (PLAN §1.11): inert lines, one text span
 * each, never Markdown, links or highlighting.
 */
export function ReviewsContent({content, onContinue, onClose}: {content: ContentPanel; onContinue: () => void; onClose: () => void}) {
  return <div className="reviews-content" data-reviews-content-state={reviewsAttr("content", content.state)} data-reviews-local={reviewsAttr("local", "true")}>
    <header className="reviews-panel-head">
      <p className="reviews-content-title"><Selected content={content} /></p>
      <button type="button" onClick={onClose}>{copy.close}</button>
    </header>
    {content.state !== "live" && (content.state === "loading"
      ? <p className="read-banner" role="status">{copy.content[content.state]}</p>
      : <ErrorCard message={copy.content[content.state]} error={content.error} className="read-banner" />)}
    {content.state === "live" && <>
      <div className="reviews-content-body">
        {content.lines.map((line, index) => <span key={index} className="reviews-line"><UntrustedText plain text={line} /></span>)}
      </div>
      {content.limited && <p className="reviews-notice">{copy.content.displayLimit}</p>}
      <p className="reviews-integrity">
        {content.totalBytes !== null && content.totalBytes !== undefined && Number.isSafeInteger(content.totalBytes) &&
          <>{copy.labels.bytes} {String(content.totalBytes)} · </>}
        {content.sha256 !== undefined && <>{copy.labels.digest} <code><UntrustedText text={hideValue(content.sha256)} /></code></>}
      </p>
      {content.next !== null && !content.limited && <button type="button" onClick={onContinue}>{copy.content.continue}</button>}
      <ObservedAt value={content.observedAt} stale={false} />
    </>}
  </div>;
}
