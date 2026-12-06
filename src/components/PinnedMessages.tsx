import { useEffect, useState } from "react";
import { fetchMessages, messageAction } from "../api/socialClient";
import type { DirectMessage } from "../types";

export default function PinnedMessages({
  userId,
  peer,
  revision,
  onUpdate,
}: {
  userId: string;
  peer: string;
  revision: number;
  onUpdate: (message: DirectMessage) => void;
}) {
  const [open, setOpen] = useState(false);
  const [pins, setPins] = useState<DirectMessage[]>([]);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);
  const [refresh, setRefresh] = useState(0);
  useEffect(() => {
    if (!open) return;
    const controller = new AbortController();
    setLoading(true);
    setError("");
    fetchMessages(userId, peer, { pinned: true, signal: controller.signal })
      .then((items) => {
        if (!controller.signal.aborted) setPins(items);
      })
      .catch((err) => {
        if (!controller.signal.aborted) setError(err.message);
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, [open, userId, peer, revision, refresh]);
  async function unpin(m: DirectMessage) {
    try {
      const result = await messageAction(m.id, m.revision || 0, "unpin");
      setPins((items) => items.filter((p) => p.id !== m.id));
      onUpdate({ ...m, pinned: false, revision: result.revision });
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not unpin message.");
    }
  }
  return (
    <div className="border-b border-red-950 px-4 text-xs">
      <button
        className="py-2 underline"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
      >
        Pinned messages
      </button>
      {open && (
        <div className="max-h-32 overflow-y-auto pb-2">
          {error ? (
            <p role="alert">
              {error}{" "}
              <button onClick={() => setRefresh((i) => i + 1)}>Retry</button>
            </p>
          ) : loading ? (
            "Loading…"
          ) : pins.length ? (
            pins.map((m) => (
              <p key={m.id} className="mb-1 break-words">
                {m.body}{" "}
                <button className="underline" onClick={() => void unpin(m)}>
                  Unpin
                </button>
              </p>
            ))
          ) : (
            "No pinned messages."
          )}
        </div>
      )}
    </div>
  );
}
