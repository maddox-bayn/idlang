import { useEffect, useRef } from "react";

// Manual playback keeps the user's sound preference and works with native controls.
export default function useFeedPlayback() {
  const root = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const feed = root.current;
    if (!feed) return;
    let current: HTMLVideoElement | null = null;
    function stop() {
      const previous = current;
      current = null;
      if (previous) {
        observer?.unobserve(previous);
        previous.pause();
      }
    }
    function checkVisibility() {
      if (!current) return;
      const rect = current.getBoundingClientRect();
      if (document.hidden || !current.isConnected || rect.bottom <= 0 ||
          rect.top >= window.innerHeight || rect.right <= 0 || rect.left >= window.innerWidth) stop();
    }
    const observer = typeof IntersectionObserver === "undefined" ? null :
      new IntersectionObserver(entries => {
        const latest = entries.filter(entry => entry.target === current).pop();
        if (latest && !latest.isIntersecting) stop();
      });
    function onPlay(event: Event) {
      const video = event.target;
      if (!(video instanceof HTMLVideoElement) || video === current) return;
      stop();
      current = video;
      observer?.observe(video);
      checkVisibility();
    }
    feed.addEventListener("play", onPlay, true);
    document.addEventListener("visibilitychange", checkVisibility);
    window.addEventListener("pagehide", stop);
    window.addEventListener("scroll", checkVisibility, true);
    return () => {
      feed.removeEventListener("play", onPlay, true);
      document.removeEventListener("visibilitychange", checkVisibility);
      window.removeEventListener("pagehide", stop);
      window.removeEventListener("scroll", checkVisibility, true);
      stop();
      observer?.disconnect();
    };
  }, []);
  return root;
}
