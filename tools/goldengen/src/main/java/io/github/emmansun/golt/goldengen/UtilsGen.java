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

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.node.ObjectNode;
import com.fasterxml.jackson.core.JsonProcessingException;
import io.joltcommunity.jolt.utils.JoltUtils;

import java.io.IOException;
import java.io.UncheckedIOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.Paths;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.HashSet;
import java.util.List;
import java.util.Set;

/**
 * Calls JoltUtils over a spread of documents and paths and writes down what came back.
 *
 * <p>No fixture in the reference implementation's corpus calls JoltUtils, so the document
 * corpus cannot measure this package: a helper is not a transform. Its own test classes are the
 * only statement of what it does, and they assert a handful of cases each. This generator does
 * what {@code FunctionGen} does for the stock functions: it drives the reference implementation
 * over the shapes the helpers branch on, so that the port is measured rather than described.
 *
 * <p>Every call gets a freshly parsed document, because most of these helpers mutate their
 * input. A call that throws is recorded with the exception's class, which is how the port's
 * errors are held to the reference's exceptions: the kind of failure is golt's to choose, the
 * verdict is not.
 *
 * <p>Usage: {@code UtilsGen <out.jsonl>}
 */
public final class UtilsGen {

    private static final ObjectMapper MAPPER = new ObjectMapper();

    /** How many paths one document is asked about, so that the corpus stays readable. */
    private static final int PATHS_PER_DOCUMENT = 12;

    /**
     * The documents. The first two are the ones JoltUtils' own tests build; the rest are the
     * shapes the helpers branch on: a scalar, an empty container, containers holding nothing but
     * empty containers, and a document with a null, an empty object and an empty array at the
     * same level, which is where {@code compactJson} stops being symmetric.
     */
    private static final String[] DOCUMENTS = {
            "{\"a\":{\"b\":[0,1,2,1.618]},\"p\":[\"m\",\"n\",{\"1\":1,\"2\":2,\"pi\":3.14159}],\"x\":\"y\"}",
            "{\"e\":{\"f\":{},\"g\":[]},\"h\":[{},[]]}",
            "{}",
            "[]",
            "null",
            "\"y\"",
            "1",
            "true",
            "{\"a\":null}",
            "{\"a\":{}}",
            "{\"a\":[]}",
            "[null]",
            "[{}]",
            "[[]]",
            "{\"a\":null,\"b\":{},\"c\":[],\"d\":1,\"e\":[1,null,2],\"f\":{\"x\":null},\"g\":[{}],\"h\":{\"y\":1}}",
            "{\"a\":[{\"b\":1},{\"b\":2}]}",
            "[[1,2],[3]]",
    };

    /**
     * Paths that name nothing, or name it the wrong way. Java's path array is an {@code
     * Object[]}, so a step can also be a Double, a Boolean or null — three shapes a JSON path can
     * hold and the helpers each treat differently.
     */
    private static final Object[][] BAD_PATHS = {
            {"pants", "shoes"},
            {"a", "b", 99},
            {"a", "b", -1},
            {0},
            {1.5},
            {true},
            {null},
            {},
    };

    private UtilsGen() {
    }

    /** A call to JoltUtils, so that the result and an exception take the same shape. */
    @FunctionalInterface
    private interface Call {
        Object run();
    }

    public static void main(String[] args) throws IOException {
        if (args.length < 1) {
            System.err.println("usage: UtilsGen <out.jsonl>");
            System.exit(2);
        }
        Path out = Paths.get(args[0]);

        StringBuilder records = new StringBuilder();
        int count = generate(records);

        Path parent = out.toAbsolutePath().getParent();
        if (parent != null) {
            Files.createDirectories(parent);
        }
        Files.write(out, records.toString().getBytes(StandardCharsets.UTF_8));
        System.out.printf("wrote %d records to %s%n", count, out);
    }

    private static int generate(StringBuilder out) throws IOException {
        for (String text : DOCUMENTS) {
            document(MAPPER.readTree(text), out);
        }
        pathSpellings(out);
        keyChainRoots(out);
        return out.toString().split("\n", -1).length - 1;
    }

    /** Every call for one document: the shape questions, then the path questions. */
    private static void document(JsonNode sourceJSON, StringBuilder out) {
        ObjectNode vacant = base("isVacantJson", sourceJSON);
        vacant.put("result", JoltUtils.isVacantJson(copy(sourceJSON)));
        emit(out, vacant);

        emitResult(out, base("isBlankJson", sourceJSON),
                () -> JoltUtils.isBlankJson(copy(sourceJSON)));

        emitResult(out, base("listKeyChains", sourceJSON),
                () -> JoltUtils.listKeyChains(copy(sourceJSON)));

        // compactJson answers the document it was given, so only the document afterwards is
        // worth writing down.
        Object compacted = copy(sourceJSON);
        ObjectNode compact = base("compactJson", sourceJSON);
        try {
            JoltUtils.compactJson(compacted);
            compact.set("after", MAPPER.valueToTree(compacted));
        } catch (RuntimeException e) {
            compact.put("error", e.getClass().getSimpleName());
        }
        emit(out, compact);

        for (String key : new String[]{"foo", "a"}) {
            Object document = copy(sourceJSON);
            ObjectNode removal = base("removeRecursive", sourceJSON);
            removal.put("key", key);
            JoltUtils.removeRecursive(document, key);
            removal.set("after", MAPPER.valueToTree(document));
            emit(out, removal);
        }

        // Writing null is not remove: the member keeps its place and the document keeps its
        // shape. That asymmetry is the one the documentation leads with, so it gets records over
        // every document rather than being assumed from the one case a test could spell.
        for (Object[] path : new Object[][]{{"a"}, {"a", "b"}}) {
            Object document = copy(sourceJSON);
            ObjectNode storingNull = base("store", sourceJSON);
            storingNull.set("path", MAPPER.valueToTree(path));
            storingNull.putNull("value");
            emitMutation(out, storingNull, document,
                    () -> (Object) JoltUtils.store(document, null, path));
        }

        for (Object[] path : pathsFor(sourceJSON)) {
            // The path is written with the types it has in Java: a String, an Integer, a Double,
            // a Boolean or null. That is what makes a wrong-typed step testable.
            ObjectNode navigate = base("navigate", sourceJSON);
            navigate.set("path", MAPPER.valueToTree(path));
            emitResult(out, navigate, () -> JoltUtils.navigate(copy(sourceJSON), path));

            ObjectNode strict = base("navigateStrict", sourceJSON);
            strict.set("path", MAPPER.valueToTree(path));
            emitResult(out, strict, () -> JoltUtils.navigateStrict(copy(sourceJSON), path));

            ObjectNode defaulting = base("navigateOrDefault", sourceJSON);
            defaulting.set("path", MAPPER.valueToTree(path));
            defaulting.put("default", "pants");
            emitResult(out, defaulting,
                    () -> JoltUtils.navigateOrDefault("pants", copy(sourceJSON), path));

            ObjectNode safe = base("navigateSafe", sourceJSON);
            safe.set("path", MAPPER.valueToTree(path));
            safe.put("default", "pants");
            emitResult(out, safe, () -> JoltUtils.navigateSafe("pants", copy(sourceJSON), path));

            Object document = copy(sourceJSON);
            ObjectNode store = base("store", sourceJSON);
            store.set("path", MAPPER.valueToTree(path));
            store.put("value", "x");
            emitMutation(out, store, document, () -> (Object) JoltUtils.store(document, "x", path));

            Object removable = copy(sourceJSON);
            ObjectNode remove = base("remove", sourceJSON);
            remove.set("path", MAPPER.valueToTree(path));
            emitMutation(out, remove, removable, () -> (Object) JoltUtils.remove(removable, path));
        }
    }

    /**
     * The paths worth asking about: every way of stopping short of a leaf, plus the ones that
     * name nothing. The bad ones come first, because the list is capped.
     */
    private static List<Object[]> pathsFor(JsonNode sourceJSON) {
        List<Object[]> paths = new ArrayList<>();
        Set<String> seen = new HashSet<>();
        for (Object[] path : BAD_PATHS) {
            if (seen.add(Arrays.toString(path))) {
                paths.add(path);
            }
        }
        for (Object[] chain : JoltUtils.listKeyChains(copy(sourceJSON))) {
            for (int length = 1; length <= chain.length && paths.size() < PATHS_PER_DOCUMENT;
                    length++) {
                Object[] prefix = Arrays.copyOf(chain, length);
                if (seen.add(Arrays.toString(prefix))) {
                    paths.add(prefix);
                }
            }
        }
        return paths.size() > PATHS_PER_DOCUMENT
                ? paths.subList(0, PATHS_PER_DOCUMENT)
                : paths;
    }

    /** The spellings, over paths that include an index and elements with no spelling at all. */
    private static void pathSpellings(StringBuilder out) {
        Object[][] spellings = {
                {"a", "b", 0},
                {0, "b"},
                {"a", 2, "pi"},
                {"x"},
                {3},
                {},
                {"a", -1},
                {""},
                {1.5},
                {true},
                {null},
        };
        for (Object[] path : spellings) {
            ObjectNode node = MAPPER.createObjectNode();
            node.put("call", "toSimpleTraversrPath");
            node.set("path", MAPPER.valueToTree(path));
            emitResult(out, node, () -> JoltUtils.toSimpleTraversrPath(path));
        }
    }

    /** The second listKeyChains, over a member of every shape that has no leaves of its own. */
    private static void keyChainRoots(StringBuilder out) throws IOException {
        Object[][] pairs = {
                {"k", "{}"},
                {"k", "{\"a\":1}"},
                {"k", "[]"},
                {"k", "[1]"},
                {"k", "null"},
                {"k", "1"},
                {0, "{\"a\":1}"},
        };
        for (Object[] pair : pairs) {
            JsonNode valueJSON = MAPPER.readTree((String) pair[1]);
            ObjectNode node = MAPPER.createObjectNode();
            node.put("call", "listKeyChainsFrom");
            node.set("key", MAPPER.valueToTree(pair[0]));
            node.set("source", valueJSON);
            emitResult(out, node, () -> JoltUtils.listKeyChains(pair[0], copy(valueJSON)));
        }
    }

    private static ObjectNode base(String call, JsonNode sourceJSON) {
        ObjectNode node = MAPPER.createObjectNode();
        node.put("call", call);
        node.set("source", sourceJSON);
        return node;
    }

    /** Records a call's answer, or the class of the exception it threw. */
    private static void emitResult(StringBuilder out, ObjectNode node, Call call) {
        try {
            node.set("result", MAPPER.valueToTree(call.run()));
        } catch (RuntimeException e) {
            node.put("error", e.getClass().getSimpleName());
        }
        emit(out, node);
    }

    /** Records both the answer and the document afterwards, which is what a mutation changed. */
    private static void emitMutation(StringBuilder out, ObjectNode node, Object document, Call call) {
        try {
            node.set("result", MAPPER.valueToTree(call.run()));
            node.set("after", MAPPER.valueToTree(document));
        } catch (RuntimeException e) {
            node.put("error", e.getClass().getSimpleName());
        }
        emit(out, node);
    }

    private static void emit(StringBuilder out, ObjectNode node) {
        try {
            out.append(MAPPER.writeValueAsString(node)).append('\n');
        } catch (IOException e) {
            throw new UncheckedIOException(e);
        }
    }

    /**
     * A fresh document for one call. These helpers mutate, and a shared document would make one
     * record depend on the one before it.
     */
    private static Object copy(JsonNode sourceJSON) {
        try {
            return MAPPER.treeToValue(sourceJSON, Object.class);
        } catch (JsonProcessingException e) {
            throw new UncheckedIOException(e);
        }
    }
}
