import { test, expect } from "@playwright/test";

const user = { id: "oche", username: "oche", display_name: "Oche" };
const ada = { id: "ada", username: "ada", display_name: "Ada" };
const ben = { id: "ben", username: "ben", display_name: "Ben" };

test("Connections opens the friend's thread and offers message actions", async ({
  page,
}) => {
  let m = {
    id: "one",
    sender_id: user.id,
    receiver_id: ada.id,
    body: "Hello",
    created_at: "2026-12-01T11:00:00Z",
    revision: 0,
    pinned: false,
  };
  let forwarded = "";
  await page.route(
    (url) => url.pathname.startsWith("/api/"),
    (route) => {
      const url = new URL(route.request().url()),
        path = url.pathname;
      if (path === "/api/auth/me") return route.fulfill({ json: { user } });
      if (path === "/api/connections")
        return route.fulfill({
          json: {
            incoming: [],
            outgoing: [],
            connected: [ada, ben].map((user) => ({ user })),
          },
        });
      if (path === "/api/messages/action") {
        const req = route.request().postDataJSON();
        if (req.action === "translate")
          return route.fulfill({ json: { translation: "Test translation" } });
        m = {
          ...m,
          revision: m.revision + 1,
          body: req.action === "edit" ? req.body : m.body,
          pinned: req.action === "pin" || (m.pinned && req.action !== "unpin"),
        };
        return route.fulfill({ json: { revision: m.revision } });
      }
      if (path === "/api/messages" && route.request().method() === "POST") {
        const req = route.request().postDataJSON();
        forwarded = req.receiver_id;
        return route.fulfill({
          json: { ...m, id: "copy", receiver_id: forwarded, body: req.body },
        });
      }
      if (path === "/api/messages")
        return route.fulfill({
          json:
            url.searchParams.has("after_id") ||
            url.searchParams.has("changes_after")
              ? []
              : [m],
        });
      return route.fulfill({ json: {} });
    },
  );
  await page.goto("/");
  await page.getByRole("button", { name: "Connections", exact: true }).click();
  await page.getByRole("button", { name: /Connected Friends/ }).click();
  await page
    .getByRole("button", { name: /Chat \/ DM/ })
    .first()
    .click();
  await expect(page).toHaveURL(
    (url) =>
      url.searchParams.get("view") === "messages" &&
      url.searchParams.get("peer") === "ada",
  );
  await expect(page.getByRole("heading", { name: "Ada" })).toBeVisible();
  const menu = page.getByRole("button", { name: "Message actions" });
  await menu.click();
  await page.getByRole("button", { name: "Translate to Idoma" }).click();
  await expect(page.getByText("Test translation")).toBeVisible();
  await menu.click();
  await page.getByRole("button", { name: "Edit", exact: true }).click();
  await page.getByLabel("Edit message").fill("Updated text");
  await page.getByRole("button", { name: "Save edit" }).click();
  await expect(page.getByText("Updated text", { exact: true })).toBeVisible();
  await menu.click();
  await page.getByRole("button", { name: "Pin", exact: true }).click();
  await expect(page.getByText("Pinned", { exact: true })).toBeVisible();
  await menu.click();
  await page.getByRole("button", { name: "Forward", exact: true }).click();
  await page.getByLabel("Forward to").selectOption("ben");
  await page.getByRole("button", { name: "Send copy" }).click();
  await expect.poll(() => forwarded).toBe("ben");
  await menu.click();
  await page.getByRole("button", { name: "Delete", exact: true }).click();
  await page.getByRole("button", { name: "Delete for both" }).click();
  await expect(
    page.getByText("Message deleted", { exact: true }),
  ).toBeVisible();
});

test("a photo can be previewed, cropped and resized before publishing", async ({
  page,
}) => {
  let upload: Buffer | undefined;
  await page.route(
    (url) => url.pathname.startsWith("/api/"),
    async (route) => {
      const path = new URL(route.request().url()).pathname;
      if (path === "/api/auth/me") return route.fulfill({ json: { user } });
      if (path === "/api/posts" && route.request().method() === "POST") {
        const req = route.request();
        const form = await new Response(req.postDataBuffer(), {
          headers: { "content-type": req.headers()["content-type"] },
        }).formData();
        upload = Buffer.from(
          await (form.get("media_file") as File).arrayBuffer(),
        );
        return route.fulfill({
          json: {
            id: "photo",
            user_id: user.id,
            media_type: "image",
            media_url: "/favicon.png",
            content: "",
            created_at: "2026-12-01",
          },
        });
      }
      return route.fulfill({
        json: path === "/api/posts" ? { total: 0, posts: [] } : {},
      });
    },
  );
  await page.goto("/?view=feed");
  await page.getByRole("button", { name: "Share Cultural Post" }).click();
  await page.getByLabel("Resource Type").selectOption("image");
  const data = await page.evaluate(() => {
    const c = document.createElement("canvas");
    c.width = 1600;
    c.height = 900;
    return c.toDataURL().split(",")[1];
  });
  await page
    .locator("#post-media-file")
    .setInputFiles({
      name: "wide.png",
      mimeType: "image/png",
      buffer: Buffer.from(data, "base64"),
    });
  const preview = page.locator("canvas");
  await expect(preview).toHaveAttribute("width", "1280");
  await expect(preview).toHaveAttribute("height", "720");
  await page.getByLabel("Framing").selectOption("1");
  await page.getByLabel("Longest edge").selectOption("640");
  await page.getByRole("button", { name: "Publish to Feed" }).click();
  await expect.poll(() => !!upload).toBeTruthy();
  const dimensions = await page.evaluate(async (bytes) => {
    const img = await createImageBitmap(new Blob([Uint8Array.from(bytes)]));
    return [img.width, img.height];
  }, Array.from(upload!));
  expect(dimensions).toEqual([640, 640]);
});
