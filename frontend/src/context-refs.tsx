import {ko} from "./i18n/ko";
import {UntrustedText} from "./untrusted-text";

export function ContextRefList({refs}: {refs: readonly string[]}) {
  if (!refs.length) return null;
  return <ul aria-label={ko.contextRefs} className="read-muted-text" style={{overflowWrap: "anywhere", minWidth: 0}}>
    {refs.map((ref, index) => <li key={index}><UntrustedText text={ref} /></li>)}
  </ul>;
}
