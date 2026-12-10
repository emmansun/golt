/*
 * Copyright 2025 The golt Authors
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */
package io.github.emmansun.golt.goldengen;

import com.fasterxml.jackson.core.JsonParser;
import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.SerializationFeature;
import com.fasterxml.jackson.databind.node.NullNode;
import com.fasterxml.jackson.databind.node.ObjectNode;
import io.joltcommunity.jolt.CardinalityTransform;
import io.joltcommunity.jolt.Chainr;
import io.joltcommunity.jolt.Defaultr;
import io.joltcommunity.jolt.Modifier;
import io.joltcommunity.jolt.removr.Removr;
import io.joltcommunity.jolt.Shiftr;
import io.joltcommunity.jolt.Sortr;
import io.joltcommunity.jolt.Transform;
import io.joltcommunity.jolt.common.Optional;

import java.io.IOException;
import java.lang.reflect.Field;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.Paths;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.TreeMap;
import java.util.function.Function;

/**
 * Runs JOLT's own test fixtures through the reference implementation and writes
 * one JSON record per line. Each record holds the input, the spec, and the value
 * JOLT actually produced -- not the value the fixture file says it should
 * produce. The two agree for every fixture that JOLT's suite accepts; where they
 * disagree the record is flagged and reported on stderr.
 *
 * <p>Usage: {@code GoldenGen <jolt-core/src/test/resources/json> <out.jsonl>}
 */
public final class GoldenGen {

    /** Mirrors JsonUtilImpl: a plain ObjectMapper that tolerates comments. */
    private static final ObjectMapper MAPPER = new ObjectMapper()
            .configure(JsonParser.Feature.ALLOW_COMMENTS, true);

    /**
     * Same as MAPPER but with object keys sorted, so two values can be compared on content
     * alone. MAPPER deliberately keeps insertion order, because that order is part of what
     * the golden corpus records.
     */
    private static final ObjectMapper CANONICAL = new ObjectMapper()
            .configure(SerializationFeature.ORDER_MAP_ENTRIES_BY_KEYS, true);

    private static final int MAX_ERROR_MESSAGE = 300;

    /**
     * Fixtures whose spec JOLT is expected to reject, and which therefore live in a
     * "negative test" list rather than a normal one. Reaching a SpecException on these is
     * the correct outcome, not a harness failure.
     */
    private static final Set<String> KNOWN_NEGATIVE = Set.of("removr/negativeTestCases");

    /** How many differing paths to record per case, to keep the corpus readable. */
    private static final int MAX_DIFFS = 5;

    private GoldenGen() {
    }

    public static void main(String[] args) throws IOException {
        if (args.length < 2) {
            System.err.println("usage: GoldenGen <jolt-test-resources/json> <out.jsonl>");
            System.exit(2);
        }
        Path root = Paths.get(args[0]);
        Path out = Paths.get(args[1]);
        if (!Files.isDirectory(root)) {
            System.err.println("not a directory: " + root);
            System.exit(2);
        }

        registerTestFunctions();

        Stats stats = new Stats();
        List<ObjectNode> records = new ArrayList<>();

        scanSingleFile(root, "shiftr", "shift", Shiftr::new, records, stats);
        scanSingleFile(root, "defaultr", "default", Defaultr::new, records, stats);
        scanSingleFile(root, "removr", "remove", Removr::new, records, stats);
        scanSingleFile(root, "cardinality", "cardinality", CardinalityTransform::new, records, stats);
        scanSingleFile(root, "chainr/integration", "chainr", Chainr::fromSpec, records, stats);
        scanSortr(root, "sortr", records, stats);
        scanModifier(root, "modifier", records, stats);

        records.sort(Comparator.comparing(r -> r.get("id").asText()));

        StringBuilder sb = new StringBuilder(records.size() * 512);
        for (ObjectNode r : records) {
            sb.append(MAPPER.writeValueAsString(r)).append('\n');
        }
        Path parent = out.toAbsolutePath().getParent();
        if (parent != null) {
            Files.createDirectories(parent);
        }
        Files.write(out, sb.toString().getBytes(StandardCharsets.UTF_8));

        System.out.printf(
                "wrote %d records to %s%n"
                        + "  spec errors      : %d%n"
                        + "  transform errors : %d%n"
                        + "  skipped (no expectation / not a case): %d%n"
                        + "  expected spec rejections : %d%n"
                        + "  fixture value differs from actual : %d%n"
                        + "  fixture type differs from actual  : %d%n",
                records.size(), out, stats.specErrors, stats.transformErrors, stats.skipped,
                stats.expectedErrors, stats.valueDiffs, stats.typeDiffs);
    }

    /** shift / default / remove / cardinality / chainr: {input, spec, expected} in one file. */
    private static void scanSingleFile(Path root, String dirName, String op,
                                       Function<Object, Transform> factory,
                                       List<ObjectNode> out, Stats stats) throws IOException {
        Path dir = root.resolve(dirName);
        if (!Files.isDirectory(dir)) {
            return;
        }
        for (Path file : jsonFiles(dir)) {
            Map<String, Object> unit = readUnit(file);
            if (unit == null) {
                stats.skipped++;
                continue;
            }
            if (!unit.containsKey("expected")) {
                stats.skipped++;
                continue;
            }
            String id = dirName + "/" + baseName(file);
            emit(id, op, id + ".json", unit.get("input"), unit.get("spec"), unit.get("expected"),
                    factory, out, stats);
        }
    }

    /** sortr stores each case as <name>/input.json plus <name>/output.json, and takes no spec. */
    private static void scanSortr(Path root, String dirName, List<ObjectNode> out, Stats stats) throws IOException {
        Path dir = root.resolve(dirName);
        if (!Files.isDirectory(dir)) {
            return;
        }
        try (var children = Files.list(dir)) {
            for (Path caseDir : children.filter(Files::isDirectory).sorted().toList()) {
                Path inputFile = caseDir.resolve("input.json");
                Path outputFile = caseDir.resolve("output.json");
                if (!Files.isRegularFile(inputFile) || !Files.isRegularFile(outputFile)) {
                    continue;
                }
                String id = dirName + "/" + caseDir.getFileName();
                try {
                    Object input = MAPPER.readValue(inputFile.toFile(), Object.class);
                    Object fixtureExpected = MAPPER.readValue(outputFile.toFile(), Object.class);
                    Object actual = new Sortr().transform(deepCopy(input));
                    ObjectNode rec = newRecord(id, "sort", id + "/input.json", input, null, null);
                    rec.set("expected", canonicalTree(actual));
                    noteExpectation(rec, fixtureExpected, actual, id, stats);
                    out.add(rec);
                } catch (Throwable t) {
                    out.add(errorRecord(id, "sort", id + "/input.json", null, "transform", t));
                    stats.transformErrors++;
                }
            }
        }
    }

    /**
     * modifier fixtures carry their expectations under mode-named keys (OVERWRITR / DEFAULTR /
     * DEFINR) rather than a single "expected", and only the keys that are present are asserted.
     * Probing for those keys reproduces exactly what ModifierTest does.
     */
    private static void scanModifier(Path root, String dirName, List<ObjectNode> out, Stats stats) throws IOException {
        Path dir = root.resolve(dirName);
        if (!Files.isDirectory(dir)) {
            return;
        }
        Path validation = dir.resolve("validation");
        for (Path file : jsonFiles(dir)) {
            if (file.startsWith(validation)) {
                stats.skipped++;
                continue;
            }
            Map<String, Object> unit = readUnit(file);
            if (unit == null) {
                stats.skipped++;
                continue;
            }
            String rel = dirName + "/" + relativeName(dir, file);
            for (ModifierMode mode : ModifierMode.values()) {
                if (!unit.containsKey(mode.key)) {
                    continue;
                }
                String id = rel.substring(0, rel.length() - ".json".length()) + "." + mode.suffix;
                Object spec = unit.get("spec");
                Object specSnapshot = snapshot(spec);
                Object context = unit.get("context");
                Object fixtureExpected = unit.get(mode.key);
                Modifier modifier;
                try {
                    modifier = mode.create(spec);
                } catch (Throwable t) {
                    out.add(markSpecFailure(id, mode.op, rel, specSnapshot, t, stats));
                    continue;
                }
                try {
                    Object inputSnapshot = deepCopy(unit.get("input"));
                    @SuppressWarnings("unchecked")
                    Map<String, Object> ctx = (Map<String, Object>) deepCopy(context);
                    Object actual = modifier.transform(deepCopy(unit.get("input")), ctx);
                    ObjectNode rec = newRecord(id, mode.op, rel, inputSnapshot, specSnapshot, context);
                    rec.set("expected", canonicalTree(actual));
                    noteExpectation(rec, fixtureExpected, actual, id, stats);
                    out.add(rec);
                } catch (Throwable t) {
                    out.add(errorRecord(id, mode.op, rel, spec, "transform", t));
                    stats.transformErrors++;
                    System.err.println("transform error: " + id + " -> " + shortMessage(t));
                }
            }
        }
    }

    private static void emit(String id, String op, String fixture, Object input, Object rawSpec,
                             Object fixtureExpected, Function<Object, Transform> factory,
                             List<ObjectNode> out, Stats stats) {
        Object spec = snapshot(rawSpec);
        Transform transform;
        try {
            transform = factory.apply(rawSpec);
        } catch (Throwable t) {
            out.add(markSpecFailure(id, op, fixture, spec, t, stats));
            return;
        }
        try {
            Object inputSnapshot = deepCopy(input);
            Object actual = transform.transform(deepCopy(input));
            ObjectNode rec = newRecord(id, op, fixture, inputSnapshot, spec, null);
            rec.set("expected", canonicalTree(actual));
            noteExpectation(rec, fixtureExpected, actual, id, stats);
            out.add(rec);
        } catch (Throwable t) {
            out.add(errorRecord(id, op, fixture, spec, "transform", t));
            stats.transformErrors++;
            System.err.println("transform error: " + id + " -> " + shortMessage(t));
        }
    }

    private static ObjectNode markSpecFailure(String id, String op, String fixture, Object spec,
                                              Throwable t, Stats stats) {
        ObjectNode rec = errorRecord(id, op, fixture, spec, "spec", t);
        if (KNOWN_NEGATIVE.contains(id)) {
            rec.put("expectError", true);
            stats.expectedErrors++;
            return rec;
        }
        stats.specErrors++;
        System.err.println("unexpected spec error: " + id + " -> " + shortMessage(t));
        return rec;
    }

    private static ObjectNode newRecord(String id, String op, String fixture, Object input,
                                        Object spec, Object context) {
        ObjectNode rec = MAPPER.createObjectNode();
        rec.put("id", id);
        rec.put("op", op);
        rec.put("fixture", fixture);
        rec.set("input", MAPPER.valueToTree(input));
        rec.set("spec", MAPPER.valueToTree(spec));
        if (context != null) {
            rec.set("context", MAPPER.valueToTree(context));
        }
        return rec;
    }

    private static ObjectNode errorRecord(String id, String op, String fixture, Object spec,
                                          String phase, Throwable t) {
        ObjectNode rec = MAPPER.createObjectNode();
        rec.put("id", id);
        rec.put("op", op);
        rec.put("fixture", fixture);
        rec.set("spec", MAPPER.valueToTree(spec));
        ObjectNode err = rec.putObject("error");
        err.put("phase", phase);
        err.put("type", t.getClass().getSimpleName());
        err.put("message", shortMessage(t));
        return rec;
    }

    private static String shortMessage(Throwable t) {
        String msg = t.getMessage() == null ? "" : t.getMessage().replace('\r', ' ').replace('\n', ' ');
        return msg.length() > MAX_ERROR_MESSAGE ? msg.substring(0, MAX_ERROR_MESSAGE) + "..." : msg;
    }

    /**
     * Compares JOLT's actual output with what the fixture file claims.
     *
     * <p>Two kinds of disagreement are worth telling apart. A value difference means the
     * fixture and this harness saw different data, so one of them is wrong. A type
     * difference means the JSON text is identical but the Java types behind it are not:
     * JOLT's own suite compares with Diffy, which ignores that, while a port still has to
     * decide what integer width to produce. Both are recorded so a port can triage without
     * going back to the fixture.
     */
    private static void noteExpectation(ObjectNode rec, Object fixtureExpected, Object actual,
                                        String id, Stats stats) {
        if (MAPPER.valueToTree(fixtureExpected).equals(MAPPER.valueToTree(actual))) {
            return;
        }
        boolean sameText;
        try {
            sameText = CANONICAL.writeValueAsString(fixtureExpected)
                    .equals(CANONICAL.writeValueAsString(actual));
        } catch (IOException e) {
            sameText = false;
        }
        if (sameText) {
            rec.put("typeDiff", true);
            stats.typeDiffs++;
            System.err.println("type differs, JSON text identical: " + id);
        } else {
            rec.put("valueDiff", true);
            stats.valueDiffs++;
            System.err.println("value differs: " + id);
        }
        List<String> diffs = new ArrayList<>();
        collectDiffs(MAPPER.valueToTree(fixtureExpected), MAPPER.valueToTree(actual), "", diffs);
        for (String d : diffs) {
            rec.withArray("diffs").add(d);
            System.err.println("    " + id + " @ " + d);
        }
    }

    /** Records the first few paths where two JSON trees disagree, with their Java node types. */
    private static void collectDiffs(JsonNode expected, JsonNode actual, String path, List<String> out) {
        if (out.size() >= MAX_DIFFS) {
            return;
        }
        JsonNode e = expected == null ? NullNode.getInstance() : expected;
        JsonNode a = actual == null ? NullNode.getInstance() : actual;
        if (e.isObject() && a.isObject()) {
            Set<String> names = new LinkedHashSet<>();
            e.fieldNames().forEachRemaining(names::add);
            a.fieldNames().forEachRemaining(names::add);
            for (String name : names) {
                collectDiffs(e.get(name), a.get(name), path.isEmpty() ? name : path + "." + name, out);
                if (out.size() >= MAX_DIFFS) {
                    return;
                }
            }
            return;
        }
        if (e.isArray() && a.isArray()) {
            int size = Math.max(e.size(), a.size());
            for (int i = 0; i < size; i++) {
                collectDiffs(i < e.size() ? e.get(i) : null, i < a.size() ? a.get(i) : null,
                        path + "[" + i + "]", out);
                if (out.size() >= MAX_DIFFS) {
                    return;
                }
            }
            return;
        }
        if (!e.equals(a)) {
            out.add(path + ": fixture=" + e + "(" + e.getNodeType()
                    + ") actual=" + a + "(" + a.getNodeType() + ")");
        }
    }

    /**
     * Two fixtures in JOLT's suite install their own functions before they run. Without that
     * registration the calls are not recognised and the fixtures cannot produce their
     * expected output, so the same two functions are installed here. They are not part of
     * JOLT's own function set.
     */
    @SuppressWarnings("unchecked")
    private static void registerTestFunctions() {
        try {
            Field stock = Modifier.class.getDeclaredField("STOCK_FUNCTIONS");
            stock.setAccessible(true);
            Map<String, Object> functions = (Map<String, Object>) stock.get(null);
            functions.put("minLabelComputation", new MinLabelComputation());
            functions.put("maxLabelComputation", new MaxLabelComputation());
        } catch (ReflectiveOperationException e) {
            throw new IllegalStateException("cannot install the fixture-only functions", e);
        }
    }

    static final class MinLabelComputation implements io.joltcommunity.jolt.modifier.function.Function {
        @Override
        @SuppressWarnings("unchecked")
        public Optional<Object> apply(Object... args) {
            Map<String, String> labels = (Map<String, String>) args[0];
            int min = Integer.MAX_VALUE;
            for (String key : labels.keySet()) {
                try {
                    min = Math.min(Integer.parseInt(key), min);
                } catch (NumberFormatException ignored) {
                    // non-numeric label keys are skipped
                }
            }
            return Optional.of(labels.get(Integer.toString(min)));
        }
    }

    static final class MaxLabelComputation implements io.joltcommunity.jolt.modifier.function.Function {
        @Override
        @SuppressWarnings("unchecked")
        public Optional<Object> apply(Object... args) {
            Map<String, String> labels = (Map<String, String>) args[0];
            int max = Integer.MIN_VALUE;
            for (String key : labels.keySet()) {
                try {
                    max = Math.max(Integer.parseInt(key), max);
                } catch (NumberFormatException ignored) {
                    // non-numeric label keys are skipped
                }
            }
            return Optional.of(labels.get(Integer.toString(max)));
        }
    }

    /**
     * Serializes with object keys in a fixed order.
     *
     * <p>JOLT's own object order is not stable: Defaultr builds its output from a HashSet
     * whose iteration order differs between builds of JOLT itself. Recording the raw order
     * would therefore make this corpus irreproducible, and key order is not part of the
     * contract a port has to honour. Keys are sorted so that regenerating gives byte-identical
     * output.
     *
     * <p>Sorting happens on the object graph rather than by re-parsing JSON. Jackson reads an
     * untyped floating point literal back as a double unless USE_BIG_DECIMAL_FOR_FLOATS is
     * enabled, so a round trip silently rounds {@code 1.5241578753238836886145403688599298
     * 7901082152E+58} to {@code 1.5241578753238838E58} — the exact digits a port has to
     * reproduce to stay faithful to JOLT's BigDecimal arithmetic.
     */
    private static JsonNode canonicalTree(Object value) {
        return MAPPER.valueToTree(sortKeys(value));
    }

    /** Copies a value, replacing every map with a key-sorted one. Scalars pass through. */
    private static Object sortKeys(Object value) {
        if (value instanceof Map<?, ?> map) {
            Map<String, Object> sorted = new TreeMap<>();
            map.forEach((key, child) -> sorted.put(String.valueOf(key), sortKeys(child)));
            return sorted;
        }
        if (value instanceof List<?> list) {
            List<Object> copy = new ArrayList<>(list.size());
            list.forEach(child -> copy.add(sortKeys(child)));
            return copy;
        }
        return value;
    }

    /** Copies a spec so that a constructor cannot mutate what the record reports. */
    private static Object snapshot(Object value) {
        try {
            return deepCopy(value);
        } catch (IOException e) {
            return value;
        }
    }

    private static Object deepCopy(Object value) throws IOException {
        if (value == null) {
            return null;
        }
        return MAPPER.readValue(MAPPER.writeValueAsBytes(value), Object.class);
    }

    @SuppressWarnings("unchecked")
    private static Map<String, Object> readUnit(Path file) {
        try {
            Object doc = MAPPER.readValue(file.toFile(), Object.class);
            if (doc instanceof Map) {
                return (Map<String, Object>) doc;
            }
            System.err.println("skipping non-object fixture: " + file);
            return null;
        } catch (IOException e) {
            System.err.println("skipping unreadable fixture: " + file + " -> " + shortMessage(e));
            return null;
        }
    }

    private static List<Path> jsonFiles(Path dir) throws IOException {
        try (var stream = Files.walk(dir)) {
            return stream
                    .filter(Files::isRegularFile)
                    .filter(p -> p.getFileName().toString().endsWith(".json"))
                    .sorted()
                    .toList();
        }
    }

    private static String baseName(Path file) {
        String name = file.getFileName().toString();
        return name.substring(0, name.length() - ".json".length());
    }

    private static String relativeName(Path dir, Path file) {
        return dir.relativize(file).toString().replace('\\', '/');
    }

    private enum ModifierMode {
        OVERWRITR("OVERWRITR", "overwrite", "modify-overwrite-beta") {
            @Override
            Modifier create(Object spec) {
                return new Modifier.Overwritr(spec);
            }
        },
        DEFAULTR("DEFAULTR", "default", "modify-default-beta") {
            @Override
            Modifier create(Object spec) {
                return new Modifier.Defaultr(spec);
            }
        },
        DEFINR("DEFINR", "define", "modify-define-beta") {
            @Override
            Modifier create(Object spec) {
                return new Modifier.Definr(spec);
            }
        };

        final String key;
        final String suffix;
        final String op;

        ModifierMode(String key, String suffix, String op) {
            this.key = key;
            this.suffix = suffix;
            this.op = op;
        }

        abstract Modifier create(Object spec);
    }

    private static final class Stats {
        int specErrors;
        int transformErrors;
        int skipped;
        int expectedErrors;
        int valueDiffs;
        int typeDiffs;
    }
}
