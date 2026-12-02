// Keep native text inert and make control and bidi formatting visible.
export function UntrustedText({text}: {text: string}) {
  return <span>{text.replace(/[\p{Cc}\p{Bidi_Control}]/gu, character =>
    `\\u{${character.codePointAt(0)!.toString(16).toUpperCase().padStart(4, "0")}}`)}</span>;
}
