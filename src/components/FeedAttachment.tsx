import { useEffect, useRef, useState } from "react";
import type { Post } from "../types";
import { restorePostAttachment } from "../api/socialClient";

export default function FeedAttachment({ post, isOwner, onRestored }: {
  post: Post; isOwner: boolean; onRestored: (url: string) => void;
}) {
  const [failed, setFailed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const [source, setSource] = useState(post.media_url);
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
  const request = useRef<AbortController | null>(null);
  const localFile = useRef("");
  const image = post.media_type === "image";
  let original: URL | undefined;
  try { original = new URL(post.media_url || "", window.location.href); } catch { /* Older posts may have an invalid URL. */ }
  const compatible = /\/uploads\/media\/db-[a-f0-9-]+\.mp4$/.test(original?.pathname || "");
  const [useWebM, setUseWebM] = useState(false);
  const uploaded = /^\/uploads\/media\/[\w-]+\.\w+$/.test(original?.pathname || "");

  useEffect(() => () => {
    request.current?.abort();
    if (localFile.current) URL.revokeObjectURL(localFile.current);
  }, []);

  async function retry(asWebM = useWebM) {
    if (busy || !original) return;
    if (!uploaded) { setFailed(false); return; }
    setBusy(true);
    setMessage("");
    const controller = new AbortController();
    request.current = controller;
    const timeout = window.setTimeout(() => controller.abort(), 120_000);
    try {
      const url = new URL(original);
      if (asWebM) url.searchParams.set("format", "webm");
      url.searchParams.set("retry", String(Date.now()));
      const response = await fetch(url, { cache: "no-store", signal: controller.signal });
      if (response.status === 404) throw new Error("The stored file is missing. Its owner can restore it with the original file.");
      if (!response.ok) throw new Error("The attachment service is unavailable. Try again shortly.");
      const blob = await response.blob();
      if (asWebM && !blob.type.startsWith("video/webm")) throw new Error("Compatible playback is temporarily unavailable.");
      if (!blob.size || !blob.type.startsWith(image ? "image/" : "video/")) throw new Error("The server returned an unreadable attachment.");
      if (localFile.current) URL.revokeObjectURL(localFile.current);
      localFile.current = URL.createObjectURL(blob);
      setSource(localFile.current);
      setFailed(false);
    } catch (err) {
      setMessage(controller.signal.aborted ? "Download timed out. Check your connection and retry." :
        err instanceof Error ? err.message : "Download failed.");
    } finally {
      window.clearTimeout(timeout);
      setBusy(false);
    }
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
    setFailed(true);
    if (original && compatible && !useWebM && (localFile.current || code === 3 || code === 4)) {
      setUseWebM(true);
      const url = new URL(original);
      url.searchParams.set("format", "webm");
      setSource(url.href);
      setFailed(false);
      return;
    }
    setMessage(localFile.current && !image ? "This device could not decode the downloaded video. Try opening the file in another player." : "");
  }

  if (!original || !["http:", "https:"].includes(original.protocol)) return <p>Attachment address unavailable.</p>;
  return <div ref={container} className="mt-4 overflow-hidden rounded-lg border border-red-900/40 bg-black">
    {failed ? <div className="space-y-3 p-4 text-sm text-neutral-300">
      <p role="status">{busy ? (useWebM ? "Preparing compatible video…" : "Loading attachment…") : message || `This ${image ? "image" : "video"} could not be loaded.`}</p>
      <button disabled={busy} className="underline" onClick={() => void retry()}>Retry</button>
      <a className="ml-4 underline" href={original.href} target="_blank" rel="noreferrer">Open original</a>
      {isOwner && uploaded && <label className="block">Restore attachment
        <input type="file" className="mt-2 block" disabled={busy}
          accept={image ? "image/jpeg,image/png,image/webp" : "video/mp4,video/webm"}
          onChange={event => { const file = event.target.files?.[0]; event.target.value = ""; void restore(file); }} />
      </label>}
    </div> : image
      ? <img src={source} alt="Post attachment" loading="lazy" className="max-h-96 w-full object-cover" onError={() => playbackFailed()} />
      : <video controls playsInline preload={nearby ? "metadata" : "none"} src={source} className="aspect-video max-h-96 w-full" onError={event => playbackFailed(event.currentTarget.error?.code)} />}
  </div>;
}
