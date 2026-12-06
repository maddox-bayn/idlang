import { useEffect, useRef, useState } from "react";

export default function PhotoEditor({
  file,
  onChange,
}: {
  file: File;
  onChange: (file: File | null) => void;
}) {
  const canvas = useRef<HTMLCanvasElement>(null);
  const [image, setImage] = useState<HTMLImageElement>();
  const [shape, setShape] = useState("full");
  const [size, setSize] = useState(1280);
  const [position, setPosition] = useState(50);
  const [error, setError] = useState("");
  useEffect(() => {
    if (file.size > 25 * 1024 * 1024) {
      setError("Choose an image of 25 MB or less.");
      return;
    }
    const url = URL.createObjectURL(file);
    const photo = new Image();
    photo.onload = () => setImage(photo);
    photo.onerror = () =>
      setError(
        "This image could not be opened. Choose a JPEG, PNG or WebP image.",
      );
    photo.src = url;
    return () => {
      photo.onload = null;
      photo.onerror = null;
      URL.revokeObjectURL(url);
    };
  }, [file]);

  useEffect(() => {
    let active = true;
    onChange(null);
    const surface = canvas.current;
    if (!surface || !image) return;
    const ctx = surface.getContext("2d");
    if (!ctx) {
      setError("Photo editing is unavailable in this browser.");
      return;
    }
    const w = image.naturalWidth,
      h = image.naturalHeight;
    const ratio = shape === "full" ? w / h : Number(shape);
    const width = Math.min(w, h * ratio),
      height = Math.min(h, w / ratio);
    const scale = Math.min(1, size / Math.max(width, height));
    surface.width = Math.max(1, Math.round(width * scale));
    surface.height = Math.max(1, Math.round(height * scale));
    ctx.drawImage(
      image,
      ((w - width) * position) / 100,
      ((h - height) * position) / 100,
      width,
      height,
      0,
      0,
      surface.width,
      surface.height,
    );
    surface.toBlob(
      (blob) => {
        if (!active) return;
        if (!blob) {
          setError("Could not prepare the image. Choose another file.");
          return;
        }
        setError("");
        onChange(
          new File(
            [blob],
            file.name.replace(/\.[^.]+$/, "") +
              (blob.type === "image/webp" ? ".webp" : ".png"),
            { type: blob.type },
          ),
        );
      },
      "image/webp",
      0.86,
    );
    return () => {
      active = false;
    };
  }, [image, shape, size, position, file, onChange]);

  return (
    <fieldset className="mt-3 space-y-2 rounded-lg border border-red-900/50 p-3">
      <legend>Photo preview</legend>
      <canvas
        ref={canvas}
        aria-label="Photo as it will appear in the feed"
        className="mx-auto max-h-56 max-w-full object-contain"
      />
      <label className="block">
        Framing{" "}
        <select
          value={shape}
          onChange={(e) => {
            onChange(null);
            setShape(e.target.value);
          }}
          className="bg-neutral-900"
        >
          <option value="full">Full image</option>
          <option value="1">Square crop</option>
          <option value="1.7777777777777777">Landscape crop</option>
        </select>
      </label>
      {shape !== "full" && (
        <label className="block">
          Crop position{" "}
          <input
            type="range"
            min="0"
            max="100"
            value={position}
            onChange={(e) => {
              onChange(null);
              setPosition(Number(e.target.value));
            }}
          />
        </label>
      )}
      <label className="block">
        Longest edge{" "}
        <select
          value={size}
          onChange={(e) => {
            onChange(null);
            setSize(Number(e.target.value));
          }}
          className="bg-neutral-900"
        >
          {[640, 1280, 1920].map((value) => (
            <option key={value} value={value}>
              {value} pixels
            </option>
          ))}
        </select>
      </label>
      {error && <p role="alert">{error}</p>}
    </fieldset>
  );
}
