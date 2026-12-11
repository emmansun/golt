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

import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.SerializationFeature;
import com.fasterxml.jackson.databind.node.ArrayNode;
import com.fasterxml.jackson.databind.node.ObjectNode;
import io.joltcommunity.jolt.Modifier;
import io.joltcommunity.jolt.common.Optional;
import io.joltcommunity.jolt.modifier.function.Function;

import java.io.IOException;
import java.io.UncheckedIOException;
import java.lang.reflect.Field;
import java.math.BigDecimal;
import java.math.BigInteger;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.Paths;
import java.util.Arrays;
import java.util.List;
import java.util.Map;

/**
 * Runs the reference implementation's stock functions over a matrix of typed arguments and
 * writes down what came back.
 *
 * <p>The document corpus cannot reach this: a spec has to be written to exercise a function,
 * and the interesting cases are about which JVM number type an argument is, which a JSON
 * document cannot say. {@code 3} and {@code 3L} are the same text, and the functions treat
 * them differently. So the matrix is typed on both ends: every argument and every result
 * carries the kind it has in the JVM.
 *
 * <p>A function that throws is recorded as having produced nothing, which is what a spec
 * sees: {@code FunctionEvaluator} swallows the exception. The matrix is therefore at the
 * boundary a document meets, not below it.
 *
 * <p>Usage: {@code FunctionGen <out.jsonl>}
 */
public final class FunctionGen {

    private static final ObjectMapper MAPPER = new ObjectMapper();

    /** Sorts object keys, so that a list or map result compares on content alone. */
    private static final ObjectMapper CANONICAL = new ObjectMapper()
            .configure(SerializationFeature.ORDER_MAP_ENTRIES_BY_KEYS, true);

    private FunctionGen() {
    }

    public static void main(String[] args) throws IOException {
        if (args.length < 1) {
            System.err.println("usage: FunctionGen <out.jsonl>");
            System.exit(2);
        }
        Path out = Paths.get(args[0]);

        Map<String, Function> functions = stockFunctions();
        StringBuilder records = new StringBuilder();
        int count = generate(functions, records);

        Path parent = out.toAbsolutePath().getParent();
        if (parent != null) {
            Files.createDirectories(parent);
        }
        Files.write(out, records.toString().getBytes(StandardCharsets.UTF_8));
        System.out.printf("wrote %d records to %s%n", count, out);
    }

    /**
     * The stock function table. It is private and static in the reference implementation, and
     * the only way in is the one its own tests use.
     */
    @SuppressWarnings("unchecked")
    private static Map<String, Function> stockFunctions() {
        try {
            Field field = Modifier.class.getDeclaredField("STOCK_FUNCTIONS");
            field.setAccessible(true);
            return (Map<String, Function>) field.get(null);
        } catch (ReflectiveOperationException e) {
            throw new IllegalStateException("cannot read Modifier.STOCK_FUNCTIONS", e);
        }
    }

    /** Builds the matrix: every case the numeric dispatch of these functions branches on. */
    private static int generate(Map<String, Function> functions, StringBuilder out) {
        // Every argument goes through the parser, so that the matrix holds the type a
        // loaded document would hand the function. Writing Long.valueOf(3) here would
        // record an answer for an input no document can produce, and the port would be
        // measured against a case it never meets.
        Object[] pool = {
                value("2"), value("-3"), value("2147483647"), value("3000000000"),
                value("123456789012345678901234567890"),
                value("2.5"), value("2.0"), value("1E+3"),
        };

        // The two-argument functions, over every pair of kinds.
        for (String name : new String[]{
                "min", "max", "intSum", "longSum", "doubleSum",
                "intSubtract", "longSubtract", "doubleSubtract", "divide", "multiply"}) {
            for (Object left : pool) {
                for (Object right : pool) {
                    record(out, functions, name, left, right);
                }
            }
        }

        // abs and avg: one argument, and avg over a pair.
        for (Object only : pool) {
            record(out, functions, "abs", only);
            record(out, functions, "avg", only);
            for (Object other : pool) {
                record(out, functions, "avg", only, other);
            }
        }

        // The rounding functions take a digit count, an optional mode, and the two numbers.
        Object[] rounding = {
                value("2"), value("-3"), value("3000000000"),
                value("2.5"), value("0.5"), value("2.0"),
        };
        Object[] digits = {value("2"), value("0"), value("-1")};
        String[] modes = {"HALF_UP", "FLOOR", "UNNECESSARY"};
        for (String name : new String[]{"multiplyAndRound", "divideAndRound"}) {
            for (Object digit : digits) {
                for (Object left : rounding) {
                    for (Object right : rounding) {
                        record(out, functions, name, digit, left, right);
                        for (String mode : modes) {
                            record(out, functions, name, digit, mode, left, right);
                        }
                    }
                }
            }
        }

        // Arguments that are not numbers at all. The functions either skip them,
        // decline, or convert them, and which one differs between them, so the
        // non-numeric branch is worth recording too.
        Object[] noise = {
                value("\"text\""), value("true"), value("[1,2]"), value("{\"a\":1}"), value("null"),
        };
        for (String name : new String[]{
                "min", "max", "abs", "avg", "intSum", "longSum", "doubleSum",
                "intSubtract", "longSubtract", "doubleSubtract", "divide", "multiply"}) {
            for (Object only : noise) {
                record(out, functions, name, only);
            }
        }

        // toString: the number-to-text rendering, at the boundaries of Java's layout.
        Object[] printable = {
                value("0"), value("-7"), value("3000000000"),
                value("123456789012345678901234567890"),
                value("0.0"), value("-0.0"),
                value("0.001"), value("0.0009"),
                value("9999999.0"), value("1.0E7"),
                value("1.2345678901234567"), value("1E+3"),
                value("\"text\""), value("true"), value("null"),
                value("[1,2.5,\"x\",null]"), value("{\"a\":1,\"b\":[]}"),
        };
        for (Object value : printable) {
            record(out, functions, "toString", value);
        }

        // The converting functions, over the same spread plus text that may or may not parse.
        Object[] convertible = {
                value("2"), value("3000000000"),
                value("123456789012345678901234567890"), value("2.5"),
                value("\"42\""), value("\"2.5\""), value("\"abc\""),
                value("\"true\""), value("true"), value("null"),
                value("[1]"),
        };
        for (String name : new String[]{"toInteger", "toLong", "toDouble", "toBoolean"}) {
            for (Object value : convertible) {
                record(out, functions, name, value);
            }
        }

        // squashDuplicates is where Java's equals shows: the kinds are not equal to each
        // other, lists are ordered, and maps are compared by content.
        String[] squashable = {
                "[1,1,2,2,2,3]",
                "[1,1.0,\"1\",true,null,null]",
                "[[1],[1.0],[1]]",
                "[{\"a\":1,\"b\":2},{\"b\":2,\"a\":1}]",
                "[{\"a\":1},{\"a\":1.0}]",
                "[1.0,1.00]",
                "[\"a\",\"a\",\"b\"]",
                "[]",
        };
        for (String text : squashable) {
            record(out, functions, "squashDuplicates", value(text));
        }
        // A map where a list is expected: the reference implementation passes it back as it
        // stands, because only a List takes the distinct() path.
        record(out, functions, "squashDuplicates", value("{\"a\":1}"));

        // The two regex functions, over the characters the dialects read differently. "."
        // and \s mean the same thing in java.util.regex and in RE2 except at the line
        // terminators — java.util.regex has five, RE2 one — and at the vertical tab, which
        // is whitespace in the first and not in the second. A value carrying one of those
        // is the only case that tells the rewrite apart from a port that kept RE2's
        // meaning, and no fixture holds one.
        //
        // A string argument is handed over as itself rather than through the parser: a
        // string is the one type the parser returns unchanged, and escaping it into JSON
        // text first would only be a way to write the same value twice.
        String[] marks = {"\r", "\u0085", "\u2028", "\u2029", "\n", "\u000b", "\t", " "};
        for (String mark : marks) {
            String text = "a" + mark + "b";
            record(out, functions, "split", ".", text);
            record(out, functions, "split", "\\s", text);
            record(out, functions, "split", "\\S", text);
            record(out, functions, "replaceAll", text, ".", "-");
            record(out, functions, "replaceAll", text, "\\s", "-");
            record(out, functions, "replaceAll", text, "\\S", "-");
        }

        return out.toString().split("\n", -1).length - 1;
    }

    /** Builds one argument from the JSON text a document would hold. */
    private static Object value(String text) {
        return parseJson(text);
    }

    private static Object parseJson(String text) {
        try {
            return MAPPER.readValue(text, Object.class);
        } catch (IOException e) {
            throw new UncheckedIOException(e);
        }
    }

    /** Calls one function and writes the record for it. */
    @SuppressWarnings("unchecked")
    private static void record(StringBuilder out, Map<String, Function> functions, String name, Object... args) {
        Optional<Object> result;
        try {
            result = (Optional<Object>) functions.get(name).apply(args);
        } catch (RuntimeException e) {
            // FunctionEvaluator swallows whatever a function raises and writes nothing.
            result = Optional.empty();
        }

        ObjectNode node = MAPPER.createObjectNode();
        node.put("function", name);
        ArrayNode encoded = node.putArray("args");
        for (Object arg : Arrays.asList(args)) {
            encoded.add(encode(arg));
        }
        if (result.isPresent()) {
            node.set("result", encode(result.get()));
        } else {
            ObjectNode empty = node.putObject("result");
            empty.put("kind", "empty");
        }
        try {
            out.append(MAPPER.writeValueAsString(node)).append('\n');
        } catch (IOException e) {
            throw new UncheckedIOException(e);
        }
    }

    /**
     * Encodes a value with the type it has in the JVM. The text of a number is its own
     * toString, which is what the document would end up holding.
     */
    private static ObjectNode encode(Object value) {
        ObjectNode node = MAPPER.createObjectNode();
        if (value == null) {
            node.put("kind", "null");
            return node;
        }
        String kind;
        if (value instanceof Integer) {
            kind = "int";
        } else if (value instanceof Long) {
            kind = "long";
        } else if (value instanceof BigInteger) {
            kind = "bigint";
        } else if (value instanceof Double) {
            kind = "double";
        } else if (value instanceof BigDecimal) {
            kind = "bigdec";
        } else if (value instanceof String) {
            kind = "string";
        } else if (value instanceof Boolean) {
            kind = "bool";
        } else if (value instanceof List) {
            kind = "list";
        } else if (value instanceof Map) {
            kind = "map";
        } else {
            kind = "other";
        }
        node.put("kind", kind);
        node.put("text", text(value, kind));
        return node;
    }

    private static String text(Object value, String kind) {
        if ("list".equals(kind) || "map".equals(kind)) {
            try {
                return CANONICAL.writeValueAsString(value);
            } catch (IOException e) {
                throw new UncheckedIOException(e);
            }
        }
        return String.valueOf(value);
    }
}
