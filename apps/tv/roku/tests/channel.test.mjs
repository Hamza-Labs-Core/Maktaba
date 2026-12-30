// Story 58.12 T01: the channel's logic on brs-engine (API client and token refresh, reaching a
// home and the subnet probe, the compat check against 58.01's shared vectors, the deep-link
// router, Back's steps and the grid's memory window). brs-engine's stdout is kept in build/logs.

import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { test } from "node:test";

import { ROKU, brsJson, runBrs, writeTest } from "./brs.mjs";

const CHECK = join(ROKU, "tests", "check.brs");

test("the channel's logic: API client, refresh, probe, deep links, Back, grid window", () => {
  const r = runBrs("channel", [join(ROKU, "tests", "channel_test.brs"), CHECK]);
  assert.deepEqual(r.failures, [], r.failures.join("\n"));
  assert.equal(r.fail, 0);
  assert.ok(r.pass >= 120, `${r.pass} checks`);
});

test("the home's Task sends a call given to it before it listened once, whatever came with it", () => {
  // a launch deep link: the Task read the link's call at its start, then heard of the two calls
  // given before it, and of the link's again. It was sent twice, and the player opened twice
  const code = `sub Main()
    m.pass = 0
    m.fail = 0
    ' signed out: a call sent is answered 401 at once, so an answer says it was sent
    m.top = {}
    m.global = {session: invalid}
    first = t_Call("parental")
    second = t_Call("home")
    link = t_Call("link")
    m.early = link
    send(m.early)
    ck_True("the call read at the start is sent", link.response <> invalid)
    link.response = invalid
    taken(first)
    taken(second)
    taken(link)
    ck_True("the calls given before it are sent", first.response <> invalid and second.response <> invalid)
    ck_True("its own event does not send it again", link.response = invalid)
    later = t_Call("video")
    taken(later)
    ck_True("a later call is sent", later.response <> invalid)
    taken(invalid)
    ck_Result()
end sub

function t_Call(id as String) as Object
    return {id: id, response: invalid, IsSameNode: t_Same}
end function

function t_Same(other as Object) as Boolean
    return m.id = other.id
end function
`;
  const r = runBrs("api-task", [writeTest("api_task_test", code), CHECK, join(ROKU, "components", "tasks", "ApiTask.brs")]);
  assert.deepEqual(r.failures, [], r.failures.join("\n"));
  assert.equal(r.fail, 0);
  assert.equal(r.pass, 4);
});

test("a screen taken off the stack is hidden first, so a late answer of it takes no focus", () => {
  const code = `sub Main()
    m.pass = 0
    m.fail = 0
    home = {name: "home", visible: true}
    player = {name: "player", visible: true}
    m.stack = {screens: [home, player], GetChildCount: t_Count, GetChild: t_Child, RemoveChildIndex: t_Remove}
    scene_Drop()
    ck_Eq("the top screen is gone", m.stack.GetChildCount(), 1)
    ck_Eq("the one under it stays", m.stack.GetChild(0).name, "home")
    ck_True("it was hidden", not player.visible)
    ck_True("the one under it is not", home.visible)
    ck_Result()
end sub

function t_Count() as Integer
    return m.screens.Count()
end function

function t_Child(i as Integer) as Object
    return m.screens[i]
end function

sub t_Remove(i as Integer)
    m.screens.Delete(i)
end sub
`;
  const r = runBrs("scene-drop", [writeTest("scene_drop_test", code), CHECK, join(ROKU, "components", "MainScene.brs")]);
  assert.deepEqual(r.failures, [], r.failures.join("\n"));
  assert.equal(r.fail, 0);
  assert.equal(r.pass, 4);
});

test("the compat check reaches every verdict of shared/compat/vectors.json (58.01)", () => {
  const vectors = JSON.parse(readFileSync(join(ROKU, "..", "..", "..", "shared", "compat", "vectors.json"), "utf8"));
  assert.ok(vectors.cases.length >= 10);
  const code = `sub Main()
    m.pass = 0
    m.fail = 0
    cases = ${brsJson(vectors.cases)}
    for each c in cases
        ck_Eq(c.name, CompatDecide(c.home, c.app), c.verdict)
    end for
    ck_Eq("1.10.0 above 1.9.0", CompatCompareVersions("1.10.0", "1.9.0"), 1)
    ck_Eq("unreadable", CompatCompareVersions("dev", "1.0.0"), invalid)
    app = CompatApp()
    ck_Eq("the channel is tv/roku", app.name + "/" + app.platform, "tv/roku")
    ck_Result()
end sub
`;
  const r = runBrs("compat", [writeTest("compat_test", code), CHECK]);
  assert.deepEqual(r.failures, [], r.failures.join("\n"));
  assert.equal(r.fail, 0);
  assert.equal(r.pass, vectors.cases.length + 3);
});
