import { describe, expect, it } from "vitest";
import { eventDates, eventHref, homeVideoMeta, recordedInput, recordedLabel, showsEvents } from "./homevideos";
import { parseRoute } from "./router";

describe("home videos", () => {
  it("labels recorded dates by how exact they are", () => {
    expect(recordedLabel({ recorded_at: "2019-07-04T14:32:00Z", recorded_precision: "time" })).toBe("4 Jul 2019, 2:32 pm");
    expect(recordedLabel({ recorded_at: "2019-07-04T00:00:00Z", recorded_precision: "day" })).toBe("4 Jul 2019");
    expect(recordedLabel({ recorded_at: "2019-07-01T00:00:00Z", recorded_precision: "year" })).toBe("2019");
    expect(recordedLabel({})).toBe("");
    expect(recordedInput({ recorded_at: "2019-07-04T14:32:00Z", recorded_precision: "day" })).toBe("2019-07-04");
  });
  it("doesn't repeat a date the name already is", () => {
    const h = { recorded_at: "2019-07-04T14:32:00Z", recorded_precision: "time" as const, place: "Toronto, Ontario, Canada" };
    expect(homeVideoMeta({ name: "4 Jul 2019, 2:32 pm", home_video: h })).toBe("Toronto");
    expect(homeVideoMeta({ name: "Fireworks", home_video: h })).toBe("4 Jul 2019, 2:32 pm · Toronto");
    expect(homeVideoMeta({ name: "Old", year: 1999 })).toBe("1999");
  });
  it("spans an event's dates", () => {
    expect(eventDates({ first: "2019-07-04T10:00:00Z", last: "2019-07-04T18:00:00Z" })).toBe("4 Jul 2019");
    expect(eventDates({ first: "2019-07-04T10:00:00Z", last: "2019-07-06T18:00:00Z" })).toBe("4–6 Jul 2019");
    expect(eventDates({ first: "2019-06-30T10:00:00Z", last: "2019-07-02T18:00:00Z" })).toBe("30 Jun – 2 Jul 2019");
    expect(eventDates({ first: "2018-12-30T10:00:00Z", last: "2019-01-02T18:00:00Z" })).toBe("30 Dec 2018 – 2 Jan 2019");
    expect(eventDates({ first: "2019-01-01T10:00:00Z", last: "2019-08-02T18:00:00Z" })).toBe("Jan – Aug 2019");
    expect(eventDates({})).toBe("");
  });
  it("has an Events tab only when turned on", () => {
    expect(showsEvents({ kind: "personal", media_type: "movie" })).toBe(true);
    expect(showsEvents({ kind: "personal", media_type: "movie", video_events: false })).toBe(false);
    expect(showsEvents({ kind: "movie", media_type: "movie" })).toBe(false);
  });
  it("routes an event's page, folders with slashes too", () => {
    expect(parseRoute(eventHref(3, "2019/Beach Trip"))).toEqual({ page: "event", libraryId: 3, folder: "2019/Beach Trip" });
  });
});
