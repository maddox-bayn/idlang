import { test, expect } from "@playwright/test";

const sender = { id: "sender-id", display_name: "Ada", username: "ada", role: "member" };
const friend = { id: "friend-id", display_name: "Oche", username: "oche", role: "member" };
const link = "https://www.idlang.com.ng/?invite=sender-id";

test("share a personal link and connect only after the recipient confirms", async ({page, context}) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.setViewportSize({width: 375, height: 780});
  let user: typeof sender | null = sender;
  let requests = 0;
  await page.route(url => url.pathname.startsWith("/api/"), async route => {
    const request = route.request();
    const url = new URL(request.url());
    if (url.pathname === "/api/auth/login") user = friend;
    if (url.pathname.startsWith("/api/auth/")) return route.fulfill({json:{user}});
    if (url.pathname === "/api/profile") {
      expect(user).toBeTruthy();
      expect(url.searchParams.get("id")).toBe(sender.id);
      return route.fulfill({json:{
        user:sender, is_owner: user?.id === sender.id, learning_profile:null,
        connection_status:requests ? "pending" : "none", connection_direction:"outgoing",
      }});
    }
    if (url.pathname === "/api/connections" && request.method() === "POST") {
      expect(request.postDataJSON()).toEqual({target_id:sender.id,action:"connect"});
      requests++;
      return route.fulfill({json:{status:"pending"}});
    }
    return route.fulfill({json:{incoming:[],connected:[],outgoing:[]}});
  });
  await page.goto("/?view=feed&peer=private");
  await page.getByRole("button",{name:"My profile"}).click();
  await page.getByText("Invite friends to connect").click();
  await page.getByRole("button",{name:"Copy link"}).click();
  await expect(page.getByText("Invitation link copied.")).toBeVisible();
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(link);
  for (const name of ["WhatsApp","Text message","Telegram","Email"]) {
    const href = await page.getByRole("link",{name,exact:true}).getAttribute("href");
    expect(decodeURIComponent(href!)).toContain(link);
  }
  user = null;
  await page.goto("/?invite=sender-id");
  await page.getByRole("button",{name:"Sign in to view profile"}).click();
  await page.getByPlaceholder("e.g. oche_odeh or oche@idlang.org").fill("oche");
  await page.getByPlaceholder("Enter your account password").fill("test-password");
  await page.getByRole("button",{name:"Sign In to Idlang",exact:true}).click();
  const connect = page.getByRole("button",{name:/Add Friend/});
  await expect(connect).toBeVisible();
  await expect(page.getByText("Invite friends to connect")).toHaveCount(0);
  expect(requests).toBe(0);
  await connect.click();
  await expect(page.getByText(/Friend Request Sent/)).toBeVisible();
  expect(requests).toBe(1);
});
