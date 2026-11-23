import {fileCopy} from "./i18n/ko";
import {FilePreviewKind, type ReadPreviewResponse} from "../../api/generated/ts/gul/v2/gul_pb";
import {highlightCode} from "./code-highlight";
import {SafeMarkdown, imageDataURL, type SafeImage} from "./safe-markdown";

// This component receives only bounded FileService data. It has no edit action.
export function FilePreview({preview, locale}: {preview: ReadPreviewResponse; locale?: "ko" | undefined}) {
 const t = fileCopy(locale);
 const note = preview.truncated ? <p role="status">{t("Preview truncated at the file read limit.")}</p> : null;
 if (preview.kind === FilePreviewKind.RASTER) {
  const src = imageDataURL({mimeType: preview.mimeType, data: preview.image});
  return <section aria-label={t("File preview")}>{src ? <img src={src} alt={t("Workspace image preview")} /> : <p>{t("Image preview unavailable.")}</p>}</section>;
 }
 if (preview.kind === FilePreviewKind.MARKDOWN) {
  const images = new Map<string, SafeImage>();
  for (const item of preview.markdownImages) images.set(item.reference, {mimeType: item.mimeType, data: item.data});
  return <section aria-label={t("File preview")}><SafeMarkdown text={preview.text} images={images} />{note}</section>;
 }
 if (preview.kind === FilePreviewKind.TEXT || preview.kind === FilePreviewKind.SVG_SOURCE) {
  return <section aria-label={t("File preview")}><pre><code className={preview.language ? `language-${preview.language}` : undefined}>{highlightCode(preview.text, preview.language)}</code></pre>{note}</section>;
 }
 return <section aria-label={t("File preview")}><p>{t("Preview unavailable for this file type or encoding.")}</p></section>;
}
