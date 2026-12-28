// Epic 58 (58.10 T02, 58.11 T01) — the shared subtitle layer: the WebVTT reader, the cue
// picker, the direction (Arabic right to left, from the language or the text) and the sizes.
import { cueText, cuesAt, loadVtt, parseTime, parseVtt } from "./index";
import { hasQuran, placedAtTop } from "./vtt";
import { BASE_FONT_PX, SUBTITLE_SCALES, SubtitleLayer, textDir, validScale } from "./layer";

const VTT = `\uFEFFWEBVTT - Maktaba
X-TIMESTAMP-MAP=MPEGTS:900000,LOCAL:00:00:00.000

NOTE a comment
that spans lines

STYLE
::cue { color: red }

1
00:00:01.000 --> 00:00:03.500 align:center line:90%
<v Huda>مرحبًا بكم</v>
في <i>مكتبة</i>

00:04.000 --> 00:05.000
Fish &amp; chips &lt;3

01:00:00.250 --> 01:00:01.000
<c.yellow>late</c> <00:00:01.500>cue

00:00:09.000 --> 00:00:08.000
backwards, dropped
`;

describe("parseVtt", () => {
  it("reads the cues and skips NOTE, STYLE, the header and bad timings", () => {
    const cues = parseVtt(VTT);
    expect(cues).toEqual([
      { start: 1, end: 3.5, text: "مرحبًا بكم\nفي مكتبة" },
      { start: 4, end: 5, text: "Fish & chips <3" },
      { start: 3600.25, end: 3601, text: "late cue" },
    ]);
  });
  it("is empty for a file that is not WebVTT", () => {
    expect(parseVtt("1\n00:00:01,000 --> 00:00:02,000\nSRT\n")).toEqual([]);
    expect(parseVtt("")).toEqual([]);
  });
  it("reads CRLF files", () => {
    expect(parseVtt("WEBVTT\r\n\r\n00:01.000 --> 00:02.000\r\nhi\r\n")).toEqual([
      { start: 1, end: 2, text: "hi" },
    ]);
  });
  it("reads times with and without hours", () => {
    expect(parseTime("00:00:01.5")).toBe(1.5);
    expect(parseTime("02:03.040")).toBeCloseTo(123.04);
    expect(parseTime("1:00:00.000")).toBe(3600);
    expect(parseTime("nope")).toBeNaN();
  });
  it("reads where a cue goes from its line setting", () => {
    for (const s of ["line:0", "line:1 align:start", "align:start line:10%", "line:49.5%,center"])
      expect(placedAtTop(s), s).toBe(true);
    for (const s of [
      "",
      "line:90%",
      "line:-1",
      "line:-3",
      "line:12",
      "line:50%",
      "position:10%",
      "line:auto",
    ])
      expect(placedAtTop(s), s).toBe(false);
  });
  it("strips tags so no markup from a file reaches the page", () => {
    expect(cueText('<b onclick="x()">bold</b><img src=x onerror=alert(1)>')).toBe("bold");
  });
  it("picks the cues showing at a time", () => {
    const cues = parseVtt(VTT);
    expect(cuesAt(cues, 0.5)).toEqual([]);
    expect(cuesAt(cues, 1).map((c) => c.start)).toEqual([1]);
    expect(cuesAt(cues, 3.5)).toEqual([]);
  });
});

describe("loadVtt", () => {
  it("reads a fetched file and reports failures", async () => {
    const ok = await loadVtt("https://h/s.vtt?sig=x", async () => new Response(VTT));
    expect(ok).toHaveLength(3);
    const errors: string[] = [];
    expect(
      await loadVtt(
        "u",
        async () => new Response("", { status: 403 }),
        (e) => errors.push(e)
      )
    ).toEqual([]);
    expect(
      await loadVtt(
        "u",
        async () => {
          throw new Error("offline");
        },
        (e) => errors.push(e)
      )
    ).toEqual([]);
    expect(errors).toEqual(["HTTP 403", "offline"]);
  });
});

describe("textDir", () => {
  it("is rtl for Arabic and the other RTL languages", () => {
    expect(textDir("anything", "ar")).toBe("rtl");
    expect(textDir("anything", "ar-SA")).toBe("rtl");
    expect(textDir("anything", "he")).toBe("rtl");
    expect(textDir("مرحبا", "en")).toBe("ltr");
  });
  it("reads the first strong letter when there is no language (AVPlay's text)", () => {
    expect(textDir("- 12 مرحبا Maktaba")).toBe("rtl");
    expect(textDir("12: Hello مرحبا")).toBe("ltr");
    expect(textDir("123 ...")).toBe("ltr");
  });
});

describe("SubtitleLayer", () => {
  let host: HTMLElement;
  beforeEach(() => {
    document.body.replaceChildren();
    host = document.createElement("div");
    document.body.appendChild(host);
  });

  it("draws the cues at a time, Arabic right to left, as text only", () => {
    const layer = new SubtitleLayer(host);
    expect(layer.element.hidden).toBe(true);
    layer.setCues(parseVtt(VTT), "ar");
    layer.render(2);
    const cue = layer.element.querySelector(".ml-cue") as HTMLElement;
    expect(layer.element.hidden).toBe(false);
    expect(cue.dir).toBe("rtl");
    expect(cue.lang).toBe("ar");
    expect(cue.textContent).toBe("مرحبًا بكم\nفي مكتبة");
    expect(layer.element.querySelector("i")).toBeNull();
    layer.render(3.6);
    expect(layer.element.hidden).toBe(true);
    expect(layer.text()).toBe("");
  });

  it("draws a cue its file places in the upper half at the top, the others below", () => {
    const layer = new SubtitleLayer(host);
    layer.setCues(
      parseVtt(
        "WEBVTT\n\n00:01.000 --> 00:03.000 line:10%,start align:center\na sign\n\n00:01.000 --> 00:04.000\nspeech\n\n00:03.000 --> 00:04.000\na sign\n"
      ),
      "en"
    );
    layer.render(2);
    expect(layer.text()).toBe("a sign\n\nspeech");
    const top = layer.element.querySelector(".ml-subs-top") as HTMLElement;
    expect(top.textContent).toBe("a sign");
    expect(layer.element.querySelectorAll(".ml-cue").length).toBe(2);
    layer.render(3.5); // the same words, now below
    expect(layer.element.querySelector(".ml-subs-top")).toBeNull();
    expect(layer.element.textContent).toBe("speecha sign");
  });

  it("shows an escaped tag in a cue as the letters it is, never as an element", () => {
    const layer = new SubtitleLayer(host);
    const cues = parseVtt(
      "WEBVTT\n\n00:00:01.000 --> 00:00:02.000\n&lt;script&gt;alert(1)&lt;/script&gt; <<b>img src=x onerror=alert(1)>\n"
    );
    layer.setCues(cues, "en");
    layer.render(1.5);
    const cue = layer.element.querySelector(".ml-cue") as HTMLElement;
    // the entities decode to text: the page shows "<script>…" and runs nothing
    expect(cue.textContent).toContain("<script>alert(1)</script>");
    expect(layer.element.querySelector("script, img, b")).toBeNull();
    expect(layer.element.querySelectorAll("*").length).toBe(
      layer.element.querySelectorAll(".ml-cue, .ml-cue > span").length
    );
  });

  it("shows AVPlay's text, its direction from the text", () => {
    const layer = new SubtitleLayer(host);
    layer.showText("<b>أهلًا</b>");
    const cue = layer.element.querySelector(".ml-cue") as HTMLElement;
    expect(cue.dir).toBe("rtl");
    // its tags removed, and set as text, never markup
    expect(cue.textContent).toBe("أهلًا");
    expect(layer.element.querySelector("b")).toBeNull();
    layer.showText("Hello", "en");
    expect((layer.element.querySelector(".ml-cue") as HTMLElement).dir).toBe("ltr");
    layer.showText(null);
    expect(layer.element.hidden).toBe(true);
  });

  it("sizes the text by the person's choice, 1 for anything else", () => {
    const layer = new SubtitleLayer(host);
    expect(layer.element.style.fontSize).toBe(`${BASE_FONT_PX}px`);
    for (const s of SUBTITLE_SCALES) {
      layer.setScale(s);
      expect(layer.element.style.fontSize).toBe(`${Math.round(BASE_FONT_PX * s)}px`);
    }
    layer.setScale(7);
    expect(layer.currentScale()).toBe(1);
    expect(validScale("2")).toBe(1);
  });

  it("takes a cue with a tag never closed for one that may hold the Quran", () => {
    const raw = [
      "<c.quran",
      "<c.quran\nالله الصمد",
      "قال <c",
      "<c.quran<i>الله الصمد</i>",
      "<i>قال</i> الشيخ",
      "٣ &lt; ٥",
      "<c.quranic>قال</c>",
    ];
    expect(raw.map(hasQuran)).toEqual([true, true, true, true, false, false, false]);
  });

  it("does not show what the home does not read after a line with the arrow", () => {
    const cues = parseVtt(
      "WEBVTT\n\n00:01.000 --> 00:02.000\nقال\n--> الله الصمد\n\n00:02.000 --> 00:03.000\nثم قال\n00:03.000 --> 00:04.000\nشكرا\n"
    );
    expect(cues.map((c) => [c.start, c.text])).toEqual([
      [1, "قال"],
      [2, "ثم قال"],
      [3, "شكرا"],
    ]);
  });

  it("draws speech in the font of the marks while told to, and never the Quran", () => {
    const file =
      "WEBVTT\n\n00:01.000 --> 00:03.000\nقال الشيخ\n\n00:02.000 --> 00:04.000\n<c.quran>الله الصمد</c>\n";
    const layer = new SubtitleLayer(host);
    const marked = () =>
      Array.from(layer.element.querySelectorAll(".ml-cue--marks")).map((e) => e.textContent);
    const cues = parseVtt(file);
    expect(cues.map((c) => !!c.quran)).toEqual([false, true]);
    layer.setCues(cues, "ar");
    layer.render(1.5);
    expect(marked()).toEqual([]);
    // turned on while the same cue shows: drawn again
    layer.setMarks(true);
    layer.render(1.5);
    expect(marked()).toEqual(["قال الشيخ"]);
    layer.render(2.5);
    expect(layer.text()).toBe("قال الشيخ\n\nالله الصمد");
    expect(marked()).toEqual(["قال الشيخ"]);
    layer.render(3.5);
    expect(marked()).toEqual([]);
    // text of the stream's own, which nobody marked, and another language
    layer.showText("الله الصمد", "ar");
    expect(marked()).toEqual([]);
    layer.setCues(parseVtt(file), "fa");
    layer.render(1.5);
    expect(marked()).toEqual([]);
    layer.setCues(parseVtt(file), "ar-EG");
    layer.render(1.5);
    expect(marked()).toEqual(["قال الشيخ"]);
    layer.setMarks(false);
    layer.render(1.6);
    expect(marked()).toEqual([]);
  });

  it("does not redraw the same text on every tick", () => {
    const layer = new SubtitleLayer(host);
    layer.setCues(parseVtt(VTT), "ar");
    layer.render(1.5);
    const first = layer.element.firstChild;
    layer.render(2.5);
    expect(layer.element.firstChild).toBe(first);
    layer.clear();
    expect(layer.element.childNodes).toHaveLength(0);
  });

  it("matches /tv/'s sizes", async () => {
    const { SUBTITLE_SCALES: tv } = await import("../../../../../web/src/bigscreen/prefs");
    expect([...SUBTITLE_SCALES]).toEqual([...tv]);
  });
});
