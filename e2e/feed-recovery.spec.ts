import {test, expect} from "@playwright/test";

test("a failed image can be recovered from a fresh download", async ({page}) => {
  const user = {id:"learner",username:"learner",display_name:"Learner",role:"member"};
  await page.route(url => url.pathname.startsWith("/api/"), route => {
    const path = new URL(route.request().url()).pathname;
    const data = path === "/api/auth/me" ? {user}
      : path === "/api/posts" ? {total:1,posts:[{id:"post",user_id:user.id,author:user,content:"A photo",media_type:"image",media_url:"/uploads/media/db-photo.png",created_at:"2026-01-01"}]}
      : path === "/api/saved" ? {items:[]} : {};
    return route.fulfill({json:data});
  });
  await page.route("**/uploads/media/db-photo.png*", route => {
    if (!new URL(route.request().url()).searchParams.has("retry")) return route.fulfill({status:503});
    return route.fulfill({path:"public/favicon.png",contentType:"image/png"});
  });
  await page.goto("/?view=feed");
  await page.getByRole("button",{name:"Retry",exact:true}).click();
  const image=page.getByRole("img",{name:"Post attachment"});
  await expect(image).toBeVisible();
  await expect.poll(()=>image.evaluate(el=>(el as HTMLImageElement).naturalWidth)).toBe(96);
});

test("an emailed link opens a reset form and returns to sign-in",async({page})=>{
  const token="a".repeat(64);
  await page.route(url => url.pathname.startsWith("/api/"), route=>{
    if(route.request().url().endsWith("/reset-password")){
      expect(route.request().postDataJSON()).toEqual({token,password:"a new strong password"});
      return route.fulfill({json:{ok:true}});
    }
    return route.fulfill({json:{user:null}});
  });
  await page.goto("/#reset-password="+token);
  await page.getByLabel("New password (at least 12 characters)",{exact:true}).fill("a new strong password");
  await page.getByLabel("Confirm new password").fill("a new strong password");
  await page.getByRole("button",{name:"Save new password"}).click();
  await expect(page.getByText("Password updated. Sign in with your new password.")).toBeVisible();
  expect(new URL(page.url()).hash).toBe("");
  await page.getByRole("button",{name:"Forgot password?"}).click();
  await page.getByLabel("Account email").fill("test@example.org");
  await page.getByRole("button",{name:"Email reset link"}).click();
  await expect(page.getByRole("status").filter({hasText:"check your inbox"})).toBeVisible();
});

test("an unsupported MP4 switches to a playable alternative", async ({page}) => {
  const user = {id:"learner",username:"learner",display_name:"Learner",role:"member"};
  const mediaURL = "/uploads/media/db-457b6347-bd47-400d-9b43-227370740996.mp4";
  await page.route(url => url.pathname.startsWith("/api/"), route => {
    const path = new URL(route.request().url()).pathname;
    if (path === "/api/auth/me") return route.fulfill({json:{user}});
    if (path === "/api/posts") return route.fulfill({json:{total:1,posts:[{id:"clip",user_id:user.id,author:user,content:"Clip",media_type:"video",media_url:mediaURL,created_at:"2026-01-01"}]}});
    return route.fulfill({json:{}});
  });
  await page.route(url => url.pathname === mediaURL, route => {
    if (new URL(route.request().url()).searchParams.get("format") === "webm") {
      return route.fulfill({path:"e2e/fixtures/playback.webm",contentType:"video/webm"});
    }
    return route.fulfill({body:"unsupported clip",contentType:"video/mp4"});
  });
  await page.goto("/?view=feed");
  const video = page.locator("video");
  await expect(video).toHaveAttribute("src", /format=webm/);
  await video.evaluate(async element => { element.muted = true; await element.play(); });
  await expect.poll(() => video.evaluate(element => element.currentTime)).toBeGreaterThan(0);
});

test("prepared feed clips show a poster and play without fetching the original", async ({page}) => {
  const user = {id:"learner", username:"learner", display_name:"Learner", role:"member"};
  const original = "/uploads/media/db-original.mp4";
  const playback = "/uploads/media/db-playback.webm";
  let originalRequests = 0;
  await page.route(url => url.pathname.startsWith("/api/"), route => {
    const path = new URL(route.request().url()).pathname;
    const post = {id:"clip", user_id:user.id, author:user, content:"Prepared clip", media_type:"video",
      media_url:original, playback_url:playback, poster_url:"/favicon.png", created_at:"2026-01-01"};
    return route.fulfill({json:path === "/api/auth/me" ? {user} : path === "/api/posts" ? {total:1, posts:[post]} : {}});
  });
  await page.route(url => url.pathname === original, route => {originalRequests++; return route.abort();});
  await page.route(url => url.pathname === playback, route => route.fulfill({path:"e2e/fixtures/playback.webm",contentType:"video/webm"}));
  await page.goto("/?view=feed");
  const video = page.locator("video");
  await video.scrollIntoViewIfNeeded();
  await expect(video).toHaveAttribute("poster", /favicon\.png$/);
  await expect(page.getByRole("button",{name:/^(Greetings|Dialects|Proverbs|Music|Oral history|Culture)$/i})).toHaveCount(0);
  await video.evaluate(async element => { element.muted = true; await element.play(); });
  await expect.poll(() => video.evaluate(element => element.currentTime)).toBeGreaterThan(0);
  expect(originalRequests).toBe(0);
});

test("starting a second feed video pauses the first and scrolling away pauses the second", async ({page}) => {
  const user = {id:"learner", username:"learner", display_name:"Learner", role:"member"};
  const posts = Array.from({length:6}, (_, index) => ({
    id:String(index), user_id:user.id, author:user, content:"Clip " + index,
    media_type:"video", media_url:"/uploads/media/fixture.webm", created_at:"2026-01-01",
  }));
  await page.setViewportSize({width:900,height:1800});
  await page.route(url => url.pathname.startsWith("/api/"), route => {
    const path = new URL(route.request().url()).pathname;
    return route.fulfill({json:path === "/api/auth/me" ? {user} : path === "/api/posts" ? {total:posts.length,posts} : {}});
  });
  await page.route("**/uploads/media/fixture.webm", route => route.fulfill({path:"e2e/fixtures/playback.webm",contentType:"video/webm"}));
  await page.goto("/?view=feed");
  const videos = page.locator("video");
  for (const index of [0,1]) {
    await videos.nth(index).evaluate(async video => {
      video.muted = true;
      video.loop = true;
      await video.play();
    });
    await expect.poll(() => videos.nth(index).evaluate(video => video.paused)).toBe(false);
  }
  await expect.poll(() => videos.first().evaluate(video => video.paused)).toBe(true);
  await videos.last().scrollIntoViewIfNeeded();
  await expect.poll(() => videos.nth(1).evaluate(video => video.paused)).toBe(true);
});
