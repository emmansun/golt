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
 * Runs the reference implementation's date functions over the JSON date subset and writes
 * down what came back.
 *
 * <p>Only the deterministic calls are recorded. {@code uuid} and {@code nowEpochMillis}
 * answer fresh values every time, and a successful {@code now} depends on the wall clock, so
 * those calls are covered by unit tests against an injected clock instead. A {@code now}
 * call that fails on its pattern or zone is deterministic, so its refusals are recorded.
 *
 * <p>The cases stay inside the intersection of the JSON date subset and java.time: the
 * fixed patterns iso 8601 shapes, UTC or IANA region zones, no daylight saving transition
 * inside an addition, and no time-only part that crosses one. The narrower choices are
 * published in docs/semantics.md and covered by the Go tests.
 *
 * <p>Usage: {@code DateGen <out.jsonl>}
 */
public final class DateGen {

    private static final ObjectMapper MAPPER = new ObjectMapper();

    /** Sorts object keys, so that a list or map result compares on content alone. */
    private static final ObjectMapper CANONICAL = new ObjectMapper()
            .configure(SerializationFeature.ORDER_MAP_ENTRIES_BY_KEYS, true);

    private static final String DATE = "yyyy-MM-dd";
    private static final String LOCAL = "yyyy-MM-dd'T'HH:mm:ss";
    private static final String LOCAL_MS = "yyyy-MM-dd'T'HH:mm:ss.SSS";
    private static final String OFFSET_X = "yyyy-MM-dd'T'HH:mm:ssX";
    private static final String OFFSET_XXX = "yyyy-MM-dd'T'HH:mm:ssXXX";
    private static final String OFFSET_MS_X = "yyyy-MM-dd'T'HH:mm:ss.SSSX";
    private static final String OFFSET_MS_XXX = "yyyy-MM-dd'T'HH:mm:ss.SSSXXX";

    private DateGen() {
    }

    public static void main(String[] args) throws IOException {
        if (args.length < 1) {
            System.err.println("usage: DateGen <out.jsonl>");
            System.exit(2);
        }
        Path out = Paths.get(args[0]);

        Map<String, Function> functions = stockFunctions();
        StringBuilder records = new StringBuilder();
        generate(functions, records);

        Path parent = out.toAbsolutePath().getParent();
        if (parent != null) {
            Files.createDirectories(parent);
        }
        Files.write(out, records.toString().getBytes(StandardCharsets.UTF_8));
        System.out.printf("wrote %d records to %s%n", records.toString().split("\n", -1).length - 1, out);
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

    private static void generate(Map<String, Function> functions, StringBuilder out) {
        fromEpochMilli(functions, out);
        toEpochMilli(functions, out);
        formatDate(functions, out);
        dateModify(functions, out, "dateAdd");
        dateModify(functions, out, "dateSubstract");
        nowRefusals(functions, out);
    }

    private static void fromEpochMilli(Map<String, Function> functions, StringBuilder out) {
        // The single-argument form uses the default pattern in UTC in both implementations.
        Object[] epochs = {
                value("0"), value("1609459200000"), value("1609459200123"),
                value("-1"), value("2.5"), value("2147483647"), value("3000000000"),
                value("-62135596800000"), value("253402300799000"), value("253402300799999"),
        };
        for (Object epoch : epochs) {
            record(out, functions, "fromEpochMilli", epoch);
        }
        record(out, functions, "fromEpochMilli", "not-a-number");
        record(out, functions, "fromEpochMilli", true);
        record(out, functions, "fromEpochMilli", value("null"));
        record(out, functions, "fromEpochMilli");
        record(out, functions, "fromEpochMilli", value("[1609459200000]"));
        record(out, functions, "fromEpochMilli", value("[]"));
        record(out, functions, "fromEpochMilli",
                value("[1609459200000,\"yyyy-MM-dd\",\"UTC\"]"));
        record(out, functions, "fromEpochMilli",
                value("[1609459200000,\"yyyy-MM-dd\",\"America/New_York\"]"));
        record(out, functions, "fromEpochMilli",
                value("[\"1609459200000\",\"yyyy-MM-dd\",\"UTC\"]"));
        record(out, functions, "fromEpochMilli",
                value("[1609459200000,\"INVALID-PATTERN\",\"UTC\"]"));
        record(out, functions, "fromEpochMilli",
                value("[1609459200000,\"yyyy-MM-dd\",\"Invalid/Timezone\"]"));

        // Every supported pattern, in zones away from daylight saving transitions. X is only
        // used where its output is Z: the reference prints +01 for a non-zero offset there,
        // while the JSON subset always writes RFC 3339's +01:00.
        Object[] millisecondEpoch = {value("1609459200123")};
        String[] utcZones = {"UTC", "GMT", "+00:00"};
        String[] regionZones = {"America/New_York", "Europe/Paris", "Asia/Kolkata", "+09:00"};
        for (String zone : utcZones) {
            for (String pattern : new String[]{
                    DATE, LOCAL, LOCAL_MS, OFFSET_X, OFFSET_XXX, OFFSET_MS_X, OFFSET_MS_XXX}) {
                record(out, functions, "fromEpochMilli", value("1609459200000"), pattern, zone);
            }
        }
        for (Object epoch : millisecondEpoch) {
            for (String zone : utcZones) {
                record(out, functions, "fromEpochMilli", epoch, LOCAL_MS, zone);
                record(out, functions, "fromEpochMilli", epoch, OFFSET_MS_XXX, zone);
            }
        }
        for (String zone : regionZones) {
            for (String pattern : new String[]{
                    DATE, LOCAL, LOCAL_MS, OFFSET_XXX, OFFSET_MS_XXX}) {
                record(out, functions, "fromEpochMilli", value("1609459200000"), pattern, zone);
            }
            record(out, functions, "fromEpochMilli", value("1609459200123"), OFFSET_MS_XXX, zone);
            record(out, functions, "fromEpochMilli", value("-1"), LOCAL_MS, zone);
        }

        // Refusals: an unknown pattern, a zone the reference refuses, wrong arity and wrong
        // argument types. Java patterns outside the JSON date subset and zones such as GMT+0
        // are refused by golt on purpose and pinned by the Go tests rather than recorded here.
        record(out, functions, "fromEpochMilli", value("1609459200000"), "INVALID-PATTERN", "UTC");
        for (String zone : new String[]{"Invalid/Timezone", "EST", "Europe"}) {
            record(out, functions, "fromEpochMilli", value("1609459200000"), OFFSET_XXX, zone);
        }
        record(out, functions, "fromEpochMilli", value("1609459200000"), OFFSET_XXX);
        record(out, functions, "fromEpochMilli", value("1609459200000"), OFFSET_XXX, "UTC", "extra");
        record(out, functions, "fromEpochMilli", value("1609459200000"), value("1"), "UTC");
        record(out, functions, "fromEpochMilli", value("1609459200000"), OFFSET_XXX, value("1"));
        record(out, functions, "fromEpochMilli", value("1609459200000"), DATE, "UTC");
        record(out, functions, "fromEpochMilli", value("1609459200000"), LOCAL_MS, "UTC");
        record(out, functions, "fromEpochMilli", value("1609459200000"), OFFSET_MS_XXX, "UTC");
    }

    private static void toEpochMilli(Map<String, Function> functions, StringBuilder out) {
        // Local dates and date-times are read in the given zone; a value with an offset names
        // its own instant and still requires a valid zone argument.
        record(out, functions, "toEpochMilli", "2021-01-01", DATE, "UTC");
        record(out, functions, "toEpochMilli", "2021-01-01", DATE, "America/New_York");
        record(out, functions, "toEpochMilli", "2021-01-01", DATE, "Europe/Paris");
        record(out, functions, "toEpochMilli", "2021-01-01", DATE, "Asia/Kolkata");
        record(out, functions, "toEpochMilli", "2021-01-01", DATE, "+05:30");
        record(out, functions, "toEpochMilli", "2021-01-01", DATE, "+09:00");
        record(out, functions, "toEpochMilli", "2021-01-15T12:30:00", LOCAL, "UTC");
        record(out, functions, "toEpochMilli", "2021-01-15T12:30:00", LOCAL, "America/New_York");
        record(out, functions, "toEpochMilli", "2021-01-15T12:30:00", LOCAL, "Europe/Paris");
        record(out, functions, "toEpochMilli", "2021-01-15T12:30:00", LOCAL, "Asia/Kolkata");
        record(out, functions, "toEpochMilli", "2021-01-15T12:30:00.123", LOCAL_MS, "UTC");
        record(out, functions, "toEpochMilli", "2021-01-15T12:30:00.123", LOCAL_MS, "America/New_York");
        record(out, functions, "toEpochMilli", "2021-01-01T00:00:00Z", OFFSET_X, "UTC");
        record(out, functions, "toEpochMilli", "2021-01-01T00:00:00Z", OFFSET_X, "Asia/Kolkata");
        record(out, functions, "toEpochMilli", "2021-01-01T00:00:00Z", OFFSET_XXX, "UTC");
        record(out, functions, "toEpochMilli", "2021-01-01T01:00:00+01:00", OFFSET_XXX, "America/New_York");
        record(out, functions, "toEpochMilli", "2021-01-01T01:00:00+01:00", OFFSET_XXX, "UTC");
        record(out, functions, "toEpochMilli", "2021-01-01T00:00:00-05:00", OFFSET_XXX, "Europe/Paris");
        record(out, functions, "toEpochMilli", "2021-01-15T12:30:00.123Z", OFFSET_MS_XXX, "UTC");
        record(out, functions, "toEpochMilli", "2021-01-15T12:30:00.123+05:30", OFFSET_MS_XXX, "UTC");
        record(out, functions, "toEpochMilli", "2021-01-15T12:30:00.123Z", OFFSET_MS_X, "UTC");
        record(out, functions, "toEpochMilli", "2020-02-29", DATE, "UTC");
        record(out, functions, "toEpochMilli", "0001-01-01", DATE, "UTC");
        record(out, functions, "toEpochMilli", "9999-12-31", DATE, "UTC");
        record(out, functions, "toEpochMilli", "9999-12-31T23:59:59.999Z", OFFSET_MS_XXX, "UTC");
        record(out, functions, "toEpochMilli",
                value("[\"2021-01-01\",\"yyyy-MM-dd\",\"UTC\"]"));

        // Refusals: malformed dates, field widths, missing offsets, leap days, patterns,
        // zones, arity and argument types.
        record(out, functions, "toEpochMilli", "not-a-date", DATE, "UTC");
        record(out, functions, "toEpochMilli", "2021-1-1", DATE, "UTC");
        record(out, functions, "toEpochMilli", "2021-01-01 ", DATE, "UTC");
        record(out, functions, "toEpochMilli", " 2021-01-01", DATE, "UTC");
        record(out, functions, "toEpochMilli", "2021-01-01T00:00:00", LOCAL_MS, "UTC");
        record(out, functions, "toEpochMilli", "2021-01-01T00:00:00.1", LOCAL_MS, "UTC");
        record(out, functions, "toEpochMilli", "2021-01-01T00:00:00.12", LOCAL_MS, "UTC");
        record(out, functions, "toEpochMilli", "2021-01-01T00:00:00.1234", LOCAL_MS, "UTC");
        record(out, functions, "toEpochMilli", "2021-01-01T00:00:00", OFFSET_XXX, "UTC");
        record(out, functions, "toEpochMilli", "2021-01-01T00:00:00Z", LOCAL, "UTC");
        record(out, functions, "toEpochMilli", "2021-01-01T00:00:00Z", OFFSET_MS_XXX, "UTC");
        record(out, functions, "toEpochMilli", "2021-01-01T00:00:00.123+01:00", OFFSET_XXX, "UTC");
        record(out, functions, "toEpochMilli", "2021-01-01T00:00:00+0100", OFFSET_XXX, "UTC");
        record(out, functions, "toEpochMilli", "2021-01-01T00:00:00+19:00", OFFSET_XXX, "UTC");
        record(out, functions, "toEpochMilli", "0000-01-01", DATE, "UTC");
        record(out, functions, "toEpochMilli", "10000-01-01", DATE, "UTC");
        record(out, functions, "toEpochMilli", "2021-01-01", "yyyy-MM-dd HH:mm:ss", "UTC");
        record(out, functions, "toEpochMilli", "2021-01-01", "INVALID-PATTERN", "UTC");
        record(out, functions, "toEpochMilli", "2021-01-01", DATE, "Invalid/Timezone");
        record(out, functions, "toEpochMilli", "2021-01-01", DATE, "EST");
        record(out, functions, "toEpochMilli", "2021-01-01", DATE);
        record(out, functions, "toEpochMilli", "2021-01-01", DATE, "UTC", "extra");
        record(out, functions, "toEpochMilli", value("20210101"), DATE, "UTC");
        record(out, functions, "toEpochMilli", "2021-01-01", value("1"), "UTC");
        record(out, functions, "toEpochMilli", "2021-01-01", DATE, value("1"));
        record(out, functions, "toEpochMilli");
    }

    private static void formatDate(Map<String, Function> functions, StringBuilder out) {
        // Three arguments: UTC on both sides.
        record(out, functions, "formatDate", "2021-01-01", DATE, DATE);
        record(out, functions, "formatDate", "2021-01-01", DATE, LOCAL);
        record(out, functions, "formatDate", "2021-01-01", DATE, OFFSET_XXX);
        record(out, functions, "formatDate", "2021-01-15T12:30:00", LOCAL, DATE);
        record(out, functions, "formatDate", "2021-01-15T12:30:00", LOCAL, LOCAL_MS);
        record(out, functions, "formatDate", "2021-01-15T12:30:00", LOCAL, OFFSET_XXX);
        record(out, functions, "formatDate", "2021-01-15T12:30:00.123", LOCAL_MS, LOCAL);
        record(out, functions, "formatDate", "2021-01-15T12:30:00.123", LOCAL_MS, LOCAL_MS);
        record(out, functions, "formatDate", "2021-01-01T01:00:00+01:00", OFFSET_XXX, DATE);
        record(out, functions, "formatDate", "2021-01-01T01:00:00+01:00", OFFSET_XXX, LOCAL);
        record(out, functions, "formatDate", "2021-01-01T01:00:00+01:00", OFFSET_XXX, OFFSET_MS_XXX);
        record(out, functions, "formatDate", "2021-01-01T00:00:00Z", OFFSET_X, LOCAL);
        record(out, functions, "formatDate", "2021-01-01T00:00:00Z", OFFSET_X, OFFSET_X);

        // Four arguments: one zone for both sides.
        record(out, functions, "formatDate", "2021-01-15", DATE, OFFSET_XXX, "Europe/Paris");
        record(out, functions, "formatDate", "2021-07-15", DATE, OFFSET_XXX, "Europe/Paris");
        record(out, functions, "formatDate", "2021-01-15T12:00:00", LOCAL, OFFSET_XXX, "America/New_York");
        record(out, functions, "formatDate", "2021-07-15T12:00:00", LOCAL, OFFSET_XXX, "America/New_York");
        record(out, functions, "formatDate", "2021-01-15T12:00:00", LOCAL, OFFSET_MS_XXX, "Asia/Kolkata");
        record(out, functions, "formatDate", "2021-01-15T12:00:00", LOCAL, OFFSET_XXX, "+09:00");
        record(out, functions, "formatDate", "2021-01-15T12:00:00", LOCAL, DATE, "Europe/Paris");
        record(out, functions, "formatDate", "2021-01-15", DATE, OFFSET_X, "UTC");

        // Five arguments: a source and a target zone.
        record(out, functions, "formatDate", "2021-01-15T12:00:00", LOCAL, OFFSET_XXX,
                "America/New_York", "Asia/Tokyo");
        record(out, functions, "formatDate", "2021-01-15T12:00:00", LOCAL, OFFSET_XXX,
                "Europe/Paris", "America/New_York");
        record(out, functions, "formatDate", "2021-07-15", DATE, LOCAL,
                "Europe/Paris", "Asia/Tokyo");
        record(out, functions, "formatDate", "2021-01-15", DATE, DATE,
                "America/New_York", "Asia/Tokyo");
        record(out, functions, "formatDate", "2021-01-01T01:00:00+01:00", OFFSET_XXX, LOCAL,
                "America/New_York", "Asia/Tokyo");
        record(out, functions, "formatDate", "2021-01-15T12:00:00", LOCAL, OFFSET_MS_XXX,
                "America/New_York", "Europe/Paris");
        record(out, functions, "formatDate", "2021-01-15T12:00:00", LOCAL, OFFSET_XXX,
                "+05:30", "-05:00");

        // Refusals: unknown patterns, patterns outside the subset, bad zones and dates,
        // arity and argument types.
        record(out, functions, "formatDate", "2021-01-01", "INVALID-PATTERN", DATE);
        record(out, functions, "formatDate", "2021-01-01", DATE, "INVALID-PATTERN");
        record(out, functions, "formatDate", "2021-01-01", DATE, DATE, "Invalid/Timezone");
        record(out, functions, "formatDate", "2021-01-01", DATE, DATE, "UTC", "EST");
        record(out, functions, "formatDate", "2021-01-01", DATE, DATE, "EST");
        record(out, functions, "formatDate", "2021-01-01", LOCAL, DATE);
        record(out, functions, "formatDate", "2021-01-01T00:00:00", DATE, LOCAL);
        record(out, functions, "formatDate", "2021-01-01T00:00:00Z", OFFSET_XXX, LOCAL, "UTC", "UTC");
        record(out, functions, "formatDate", "2021-01-01", DATE);
        record(out, functions, "formatDate", "2021-01-01", DATE, LOCAL, "UTC", "UTC", "extra");
        record(out, functions, "formatDate", value("20210101"), DATE, LOCAL);
        record(out, functions, "formatDate", "2021-01-01", value("1"), LOCAL);
        record(out, functions, "formatDate", "2021-01-01", DATE, LOCAL, value("1"));
        record(out, functions, "formatDate", "2021-01-01", DATE, LOCAL, "UTC", value("1"));
        record(out, functions, "formatDate");
    }

    private static void dateModify(Map<String, Function> functions, StringBuilder out, String name) {
        // Calendar arithmetic: years and months in one clamped step, then calendar days.
        record(out, functions, name, "2021-01-31T10:00:00", LOCAL, "P1M", "UTC");
        record(out, functions, name, "2020-02-29T10:00:00", LOCAL, "P1Y", "UTC");
        record(out, functions, name, "2020-02-29T10:00:00", LOCAL, "P1Y1M", "UTC");
        record(out, functions, name, "2020-02-29T10:00:00", LOCAL, "P2Y1M", "UTC");
        record(out, functions, name, "2021-01-31T10:00:00", LOCAL, "P1M1D", "UTC");
        record(out, functions, name, "2021-01-15T10:00:00", LOCAL, "P1Y2M3D", "UTC");
        record(out, functions, name, "2021-01-15T00:00:00", DATE, "P2W", "UTC");
        record(out, functions, name, "2021-01-15", DATE, "P2W", "UTC");
        record(out, functions, name, "2021-01-01", DATE, "P1D", "UTC");
        record(out, functions, name, "2021-03-31T10:00:00", LOCAL, "P1M", "UTC");
        record(out, functions, name, "2020-02-29T10:00:00", LOCAL, "P1Y1M", "UTC");
        record(out, functions, name, "2020-03-01T00:00:00", LOCAL, "P1D", "UTC");
        record(out, functions, name, "2021-01-15T10:00:00", LOCAL, "PT2H", "UTC");
        record(out, functions, name, "2021-01-15T10:00:00", LOCAL, "PT30M", "UTC");
        record(out, functions, name, "2021-01-15T10:00:00.250", LOCAL_MS, "PT1.5S", "UTC");
        record(out, functions, name, "2021-01-15T10:00:00", LOCAL, "P1DT2H", "UTC");
        record(out, functions, name, "2021-01-15T10:00:00", LOCAL, "PT24H", "UTC");
        record(out, functions, name, "2021-01-15T10:00:00", LOCAL, "p1d", "UTC");

        // Region and fixed zones, with no transition inside the step.
        record(out, functions, name, "2021-07-15T12:00:00-04:00", OFFSET_XXX, "P1D", "America/New_York");
        record(out, functions, name, "2021-01-15T12:00:00-05:00", OFFSET_XXX, "P1M", "America/New_York");
        record(out, functions, name, "2021-07-15T12:00:00-04:00", OFFSET_XXX, "P1M", "America/New_York");
        record(out, functions, name, "2021-03-01T12:00:00+01:00", OFFSET_XXX, "P1M", "Europe/Paris");
        record(out, functions, name, "2021-01-15T12:00:00", LOCAL, "P1D", "Europe/Paris");
        record(out, functions, name, "2021-07-15T12:00:00", LOCAL, "P1D", "Europe/Paris");
        record(out, functions, name, "2021-01-15", DATE, "P1D", "Asia/Kolkata");
        record(out, functions, name, "2021-01-15T12:00:00", LOCAL, "PT1H", "+09:00");
        record(out, functions, name, "2021-01-15T12:00:00", LOCAL, "P1D", "GMT");
        record(out, functions, name, "2021-01-15T12:00:00+01:00", OFFSET_XXX, "P1D", "America/New_York");

        // Refusals: durations outside the grammar, unknown patterns and zones, malformed
        // dates, arity and argument types.
        for (String duration : new String[]{
                "", "invalid-duration", "P", "PT", "P1DT", "P1D2H", "PT1H2M3X", "P1X", "PT.5S", "PT1.1234567890S"}) {
            record(out, functions, name, "2021-01-15T10:00:00", LOCAL, duration, "UTC");
        }
        record(out, functions, name, "2021-01-15T10:00:00", "yyyy-MM-dd HH:mm:ss", "P1D", "UTC");
        record(out, functions, name, "2021-01-15T10:00:00", "INVALID-PATTERN", "P1D", "UTC");
        record(out, functions, name, "2021-01-15T10:00:00", LOCAL, "P1D", "Invalid/Timezone");
        record(out, functions, name, "2021-01-15T10:00:00", LOCAL, "P1D", "EST");
        record(out, functions, name, "2021-01-15", DATE, "P1D", "UTC");
        record(out, functions, name, "2021-01-15T10:00:00", DATE, "P1D", "UTC");
        record(out, functions, name, "2021-01-15T10:00:00", LOCAL, "P1D");
        record(out, functions, name, "2021-01-15T10:00:00", LOCAL, "P1D", "UTC", "extra");
        record(out, functions, name, value("20210115"), LOCAL, "P1D", "UTC");
        record(out, functions, name, "2021-01-15T10:00:00", LOCAL, value("1"), "UTC");
        record(out, functions, name, "2021-01-15T10:00:00", LOCAL, "P1D", value("1"));
        record(out, functions, name);
    }

    private static void nowRefusals(Map<String, Function> functions, StringBuilder out) {
        // A successful now depends on the wall clock and is covered by the Go tests with an
        // injected clock; its refusals are deterministic and recorded here.
        record(out, functions, "now", "INVALID-PATTERN", "UTC");
        record(out, functions, "now", OFFSET_XXX, "Invalid/Timezone");
        record(out, functions, "now", OFFSET_XXX, "EST");
        record(out, functions, "now", value("1"), "UTC");
        record(out, functions, "now", OFFSET_XXX, value("1"));
        record(out, functions, "now", OFFSET_XXX);
        record(out, functions, "now", OFFSET_XXX, "UTC", "extra");
        record(out, functions, "now");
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
