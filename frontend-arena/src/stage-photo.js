// The hero uses full-frame display copies, never the old background-erased cutouts.
// The caller provides a photoURL-validated original, with a local fallback.
export function stagePhotoSource(original) {
  let url;
  try { url = new URL(original); } catch { return original; }
  const match = /^\/assets\/players\/([a-z0-9-]+\.webp)$/.exec(url.pathname);
  if (!['http:', 'https:'].includes(url.protocol) || !match || match[1] === 'default-avatar.webp') return original;
  return 'assets/portraits/stage-full-v2/' + match[1];
}
