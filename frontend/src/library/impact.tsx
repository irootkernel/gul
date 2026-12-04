// Tokenize the producer's original JSON without interpreting number tokens
// or enumerating object properties in JavaScript.
export function impactTokens(source: string): string[] {
  const token = /"(?:[^"\\\u0000-\u001f]|\\(?:["\\/bfnrt]|u[0-9a-fA-F]{4}))*"|-?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?(?:[eE][+-]?[0-9]+)?|true|false|null|[{}[\]:,]|[ \t\r\n]+/gy;
  const result: string[] = [];
  let offset = 0;
  while (offset < source.length) {
    const next = token.exec(source);
    if (!next) return [];
    result.push(next[0]);
    offset = token.lastIndex;
  }
  return result;
}

export function ImpactText({source}: {source: string}) {
  return <pre className="library-impact" aria-label="Haeryong 변경 영향">{impactTokens(source).join("")}</pre>;
}
