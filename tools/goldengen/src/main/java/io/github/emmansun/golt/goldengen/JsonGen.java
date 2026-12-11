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
import com.fasterxml.jackson.databind.node.ObjectNode;
import io.joltcommunity.jolt.JsonUtils;

import java.io.IOException;
import java.io.UncheckedIOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.Paths;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.List;

/**
 * Reads JSON with the reference implementation's own reader and writes down what came back.
 *
 * <p>{@code JsonUtils} is not a transform, so no fixture exercises it: it is how a JOLT caller
 * turns bytes into a document, and its one decision of substance is that Jackson's
 * {@code ALLOW_COMMENTS} is on. That decision is not decoration — 63 of the 164 fixtures carry
 * comments and cannot be read without it — so a port that reads a JOLT spec file has to make
 * the same one. This generator holds the port to the reference rather than to a reading of
 * Jackson's documentation: the cases below are the boundaries of the comment syntax, and the
 * reference's answer, exception included, is the record.
 *
 * <p>Two of the records quote a fixture verbatim, so that the corpus carries the evidence that
 * this syntax is used rather than merely available.
 *
 * <p>Usage: {@code JsonGen <fixtures> <out.jsonl>}
 */
public final class JsonGen {

    private static final ObjectMapper MAPPER = new ObjectMapper();

    /**
     * The cases. Each one is a question about where a comment may start and where it ends, and
     * about what the reader does with the bytes that only look like one.
     */
    private static final String[][] CASES = {
            {"line-comment-between-members",
                    "{\n  \"a\": 1, // the first\n  \"b\": 2\n}"},
            {"line-comment-after-the-last-member",
                    "{\"a\": 1}// done"},
            {"line-comment-ended-by-a-line-feed",
                    "{\"a\": 1, // one\n\"b\": 2}"},
            {"line-comment-ended-by-a-carriage-return",
                    "{\"a\": 1, // one\r\"b\": 2}"},
            {"line-comment-ended-by-a-carriage-return-and-line-feed",
                    "{\"a\": 1, // one\r\n\"b\": 2}"},
            {"block-comment-between-members",
                    "{\"a\": /* first */ 1, \"b\": 2}"},
            {"block-comment-over-several-lines",
                    "[\n1,\n/* one\n   two\n   three */2\n]"},
            {"a-second-opener-inside-a-block-comment-is-text",
                    "{\"a\": 1 /* one /* still one */}"},
            {"block-comment-that-never-closes",
                    "{\"a\": 1 /* nope"},
            {"a-block-comment-opened-and-then-a-slash",
                    "/*/"},
            {"a-block-comment-with-a-space-before-the-slash",
                    "{\"a\": 1 /* * / }"},
            {"a-slash-inside-a-string-is-not-a-comment",
                    "{\"url\": \"http://example.com/a//b\"}"},
            {"a-block-opener-inside-a-string-is-not-a-comment",
                    "{\"a\": \"/* not a comment */\"}"},
            {"an-escaped-quote-does-not-end-the-string",
                    "{\"a\": \"say \\\"//no\\\" twice\"}"},
            {"an-escaped-backslash-before-a-quote-still-ends-the-string",
                    "{\"a\": \"back\\\\\", // gone\n\"b\": 2}"},
            {"two-numbers-across-a-comment-in-an-array",
                    "[1/* one */2]"},
            {"two-numbers-across-a-comment-in-an-object",
                    "{\"a\": 1/* one */2}"},
            {"a-comment-between-a-key-and-its-colon",
                    "{\"a\" /* k */ : 1}"},
            {"a-comment-between-a-colon-and-its-value",
                    "{\"a\": /* v */ 1}"},
            {"a-comment-inside-an-array-between-elements",
                    "[1, // one\n 2]"},
            {"a-comment-inside-a-nested-array",
                    "{\"a\": [1, /* x */ [2, // two\n3]]}"},
            {"a-comment-before-the-document",
                    "/* head */ {\"a\": 1}"},
            {"a-comment-after-the-document",
                    "{\"a\": 1} /* tail */"},
            {"a-line-comment-that-holds-a-block-closer",
                    "{\"a\": 1 // this */ is text\n}"},
            {"a-comment-that-holds-a-quote-and-a-backslash",
                    "{\"a\": 1 /* \" and \\ and */ }"},
            {"a-comment-that-holds-non-ascii",
                    "{\"a\": 1 // 注释，一个字\n}"},
            {"nothing-but-a-line-comment",
                    "// nothing here"},
            {"nothing-but-a-block-comment",
                    "/* nothing here */"},
            {"no-input-at-all",
                    ""},
            {"whitespace-and-comments-only",
                    " \n\t /* x */ \n "},
    };

    /**
     * Fixtures quoted verbatim into the corpus. They are the smallest commented ones, so that the
     * corpus proves the syntax is used without carrying a copy of the fixture tree.
     */
    private static final String[] FIXTURES = {
            "shiftr/transposeSimple3.json",
            "shiftr/transposeLHS2.json",
            "shiftr/transposeLHS1.json",
            "cardinality/starTestData.json",
    };

    private JsonGen() {
    }

    public static void main(String[] args) throws IOException {
        if (args.length < 2) {
            System.err.println("usage: JsonGen <fixtures> <out.jsonl>");
            System.exit(2);
        }
        Path fixtures = Paths.get(args[0]);
        Path out = Paths.get(args[1]);

        StringBuilder records = new StringBuilder();
        int count = generate(fixtures, records);

        Path parent = out.toAbsolutePath().getParent();
        if (parent != null) {
            Files.createDirectories(parent);
        }
        Files.write(out, records.toString().getBytes(StandardCharsets.UTF_8));
        System.out.printf("wrote %d records to %s%n", count, out);
    }

    private static int generate(Path fixtures, StringBuilder out) throws IOException {
        List<ObjectNode> records = new ArrayList<>();
        for (String[] c : CASES) {
            records.add(record("comments/" + c[0], c[1], null));
        }
        for (String name : FIXTURES) {
            Path file = fixtures.resolve(name);
            String source = Files.readString(file, StandardCharsets.UTF_8);
            records.add(record("fixtures/" + name, source, name));
        }
        // Sorted by id, so that a regeneration that changed nothing produces a file that
        // diffs as nothing.
        records.sort(Comparator.comparing(node -> node.get("id").asText()));
        for (ObjectNode node : records) {
            emit(out, node);
        }
        return records.size();
    }

    /** One source read by the reference implementation: its document, or the class it threw. */
    private static ObjectNode record(String id, String source, String fixture) {
        ObjectNode node = MAPPER.createObjectNode();
        node.put("id", id);
        if (fixture != null) {
            node.put("fixture", fixture);
        }
        node.put("source", source);
        try {
            node.set("result", MAPPER.valueToTree(JsonUtils.jsonToObject(source)));
        } catch (RuntimeException e) {
            node.put("error", e.getClass().getSimpleName());
        }
        return node;
    }

    private static void emit(StringBuilder out, ObjectNode node) {
        try {
            out.append(MAPPER.writeValueAsString(node)).append('\n');
        } catch (IOException e) {
            throw new UncheckedIOException(e);
        }
    }
}
