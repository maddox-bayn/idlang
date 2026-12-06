import { useEffect, useRef, useState } from "react";
import type { Post } from "../types";
import { restorePostAttachment } from "../api/socialClient";

export default function FeedAttachment({ post, isOwner, onRestored }: {
  post: Post; isOwner: boolean; onRestored: (url: string) => void;
}) {
  const [failed, setFailed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const [source, setSource] = useState(post.playback_url || post.media_url);
  const container = useRef<HTMLDivElement>(null);
  const [nearby, setNearby] = useState(false);
  useEffect(() => {
    if (!container.current || !("IntersectionObserver" in window)) { setNearby(true); return; }
    const observer = new IntersectionObserver(entries => {
      if (entries.some(entry => entry.isIntersecting)) { setNearby(true); observer.disconnect(); }
    }, { rootMargin: "160px" });
    observer.observe(container.current);
    return () => observer.disconnect();
  }, []);
  const image = post.media_type === "image";
  let original: URL | undefined;
  try { original = new URL(post.media_url || "", window.location.href); } catch { /* Older posts may have an invalid URL. */ }
  const compatible = /\/uploads\/media\/db-[a-f0-9-]+\.mp4$/.test(original?.pathname || "");
  const [useWebM, setUseWebM] = useState(false);
  const uploaded = /^\/uploads\/media\/[\w-]+\.\w+$/.test(original?.pathname || "");

  function retry() {
    if (!original || busy) return;
    const url = new URL(source || original.href, window.location.href);
    if (uploaded && url.origin === original.origin) url.searchParams.set("retry", String(Date.now()));
    setSource(url.href);
    setMessage("");
    setFailed(false);
  }

  async function restore(file?: File) {
    if (!file || busy || !original) return;
    setBusy(true);
    try {
      const result = await restorePostAttachment(post.id, file, original.pathname);
      onRestored(result.media_url);
    } catch (err) {
      setMessage(err instanceof Error ? err.message : "Could not restore the attachment.");
    } finally { setBusy(false); }
  }

  function playbackFailed(code?: number) {
    if (post.playback_url && source && new URL(source, window.location.href).pathname === new URL(post.playback_url, window.location.href).pathname) {
      setSource(post.media_url);
      return;
    }
    setFailed(true);
    if (original && compatible && !useWebM && (code === 3 || code === 4)) {
      setUseWebM(true);
      const url = new URL(original);
      url.searchParams.set("format", "webm");
      setSource(url.href);
      setFailed(false);
      return;
    }
    setMessage("");
  }

  if (!original || !["http:", "https:"].includes(original.protocol)) return <p>Attachment address unavailable.</p>;
  return <div ref={container} className="mt-4 overflow-hidden rounded-lg border border-red-900/40 bg-black">
    {failed ? <div className="space-y-3 p-4 text-sm text-neutral-300">
      <p role="status">{busy ? "Restoring attachment…" : message || `This ${image ? "image" : "video"} could not be loaded.`}</p>
      <button disabled={busy} className="underline" onClick={() => void retry()}>Retry</button>
      <a className="ml-4 underline" href={original.href} target="_blank" rel="noreferrer">Open original</a>
      {isOwner && uploaded && <label className="block">Restore attachment
        <input type="file" className="mt-2 block" disabled={busy}
          accept={image ? "image/jpeg,image/png,image/webp" : "video/mp4,video/webm"}
          onChange={event => { const file = event.target.files?.[0]; event.target.value = ""; void restore(file); }} />
      </label>}
    </div> : image
      ? <img src={source} alt="Post attachment" loading="lazy" className="mx-auto block max-h-96 max-w-full object-contain" onError={() => playbackFailed()} />
      : <video controls playsInline poster={nearby ? post.poster_url : undefined} preload={nearby ? "metadata" : "none"} src={source} className="aspect-video max-h-96 w-full" onError={event => playbackFailed(event.currentTarget.error?.code)} />}
  </div>;
}
