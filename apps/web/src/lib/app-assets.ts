/** Vite puts the content hashes for the entry script and styles in the app shell. */
export function appAssetSignature(shell: Document): string | null {
  const scripts = Array.from(shell.head.querySelectorAll('script[type="module"][src^="/assets/"]'),
    (script) => script.getAttribute("src"))
  if (!scripts.length || !shell.getElementById("root")) return null

  const styles = Array.from(shell.head.querySelectorAll('link[rel="stylesheet"][href^="/assets/"]'),
    (style) => style.getAttribute("href"))
  return [...scripts, ...styles].sort().join("\n")
}
