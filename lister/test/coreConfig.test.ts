import { describe, expect, test } from "bun:test";
import {
  buildCoreConfig,
  extractVerbosityFromArgv,
  parseEnvConfig,
  parseOnce,
  parseVerbosityLevel,
} from "../src/coreConfig";

describe("parseVerbosityLevel", () => {
  test.each([
    ["0", 0],
    ["1", 1],
    ["3", 3],
    ["4", 4],
    [" 2 ", 2],
  ])("accepts %p", (input, expected) => {
    expect(parseVerbosityLevel(input)).toBe(expected);
  });

  test.each(["5", "-1", "3.5", "abc", "1e2", ""])("rejects %p", (input) => {
    expect(parseVerbosityLevel(input)).toBeUndefined();
  });
});

describe("parseOnce", () => {
  test.each([
    ["true", true],
    ["1", true],
    ["TRUE", true],
    [" false ", false],
    ["0", false],
  ])("accepts %p", (input, expected) => {
    expect(parseOnce(input)).toBe(expected);
  });

  test.each(["yes", "on", "", "2", "truefalse"])("rejects %p", (input) => {
    expect(parseOnce(input)).toBeUndefined();
  });
});

describe("parseEnvConfig", () => {
  test("parses each variable independently", () => {
    const { values, issues } = parseEnvConfig({
      LISTER_CONFIG: "custom.toml",
      LISTER_OTLP_ENDPOINT: "collector:4317",
      LISTER_ONCE: "true",
      LISTER_VERBOSITY: "3",
    });
    expect(issues).toEqual([]);
    expect(values).toEqual({
      configPath: "custom.toml",
      otlpEndpoint: "collector:4317",
      once: true,
      verbosity: 3,
    });
  });

  test("an invalid variable does not discard the valid ones", () => {
    const { values, issues } = parseEnvConfig({
      LISTER_CONFIG: "keep.toml",
      LISTER_VERBOSITY: "not-a-number",
    });
    expect(values.configPath).toBe("keep.toml");
    expect(values.verbosity).toBeUndefined();
    expect(issues).toHaveLength(1);
    expect(issues[0]).toMatchObject({
      variable: "LISTER_VERBOSITY",
      value: "not-a-number",
    });
  });

  test("reports an out-of-range verbosity", () => {
    const { values, issues } = parseEnvConfig({ LISTER_VERBOSITY: "9" });
    expect(values.verbosity).toBeUndefined();
    expect(issues).toHaveLength(1);
    expect(issues[0].variable).toBe("LISTER_VERBOSITY");
  });

  test("reports an invalid LISTER_ONCE", () => {
    const { values, issues } = parseEnvConfig({ LISTER_ONCE: "maybe" });
    expect(values.once).toBeUndefined();
    expect(issues).toHaveLength(1);
    expect(issues[0].variable).toBe("LISTER_ONCE");
  });

  test("empty values are ignored without issues", () => {
    const { values, issues } = parseEnvConfig({ LISTER_VERBOSITY: "" });
    expect(values).toEqual({});
    expect(issues).toEqual([]);
  });
});

describe("extractVerbosityFromArgv", () => {
  test.each([
    [["-v"], 1],
    [["-vv"], 2],
    [["-vvv"], 3],
    [["-vvvv"], 4],
    [["-vvvvv"], 4],
    [["--verbose"], 1],
  ])("count style %p -> %d", (argv, expected) => {
    expect(extractVerbosityFromArgv(argv).level).toBe(expected);
  });

  test.each([
    [["--verbosity", "3"], 3],
    [["--verbosity=2"], 2],
    [["-v3"], 3],
    [["-v", "3"], 3],
    [["--verbosity", "0"], 0],
  ])("explicit %p -> %d", (argv, expected) => {
    expect(extractVerbosityFromArgv(argv).level).toBe(expected);
  });

  test("returns undefined when no verbosity flag is present", () => {
    expect(
      extractVerbosityFromArgv(["--config", "x.toml"]).level,
    ).toBeUndefined();
  });

  test("leaves unrelated tokens in place", () => {
    const result = extractVerbosityFromArgv([
      "--config",
      "x.toml",
      "-vv",
      "--once",
    ]);
    expect(result.level).toBe(2);
    expect(result.rest).toEqual(["--config", "x.toml", "--once"]);
  });

  test("reports an invalid explicit level", () => {
    const result = extractVerbosityFromArgv(["--verbosity", "9"]);
    expect(result.error).toContain("9");
  });

  test("reports a missing value for --verbosity", () => {
    const result = extractVerbosityFromArgv(["--verbosity"]);
    expect(result.error).toContain("requires a value");
  });

  test("stops flag parsing at --", () => {
    const result = extractVerbosityFromArgv(["--", "-vvvv"]);
    expect(result.level).toBeUndefined();
    expect(result.rest).toEqual(["--", "-vvvv"]);
  });
});

describe("buildCoreConfig", () => {
  test("applies defaults", () => {
    expect(buildCoreConfig({}, {})).toEqual({
      configPath: "lister.config.toml",
      otlpEndpoint: "",
      once: false,
      verbosity: 1,
    });
  });

  test("flags override env which overrides defaults", () => {
    const config = buildCoreConfig(
      { verbosity: 2 },
      { verbosity: 4, once: true, configPath: "env.toml" },
    );
    expect(config.verbosity).toBe(2);
    expect(config.once).toBe(true);
    expect(config.configPath).toBe("env.toml");
  });
});
