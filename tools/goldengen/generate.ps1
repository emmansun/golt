#requires -Version 5.1
<#
.SYNOPSIS
    Regenerates testdata/golden.jsonl, testdata/functions.jsonl, testdata/dates.jsonl,
    testdata/utils.jsonl, testdata/json.jsonl or testdata/stock.jsonl from JOLT itself.

.DESCRIPTION
    Compiles the generators against the reference JOLT implementation and runs one
    of them: GoldenGen walks JOLT's own test fixtures, FunctionGen calls the stock
    functions over a typed matrix of arguments, DateGen calls the date functions over the
    JSON date subset, UtilsGen calls JoltUtils over a
    spread of documents and paths, JsonGen reads JSON with JsonUtils, so that
    the comment syntax a spec file may use is measured the way Jackson measures it,
    and StockGen runs the stock specs compiled from the synthetic mapping tables in
    mapping/testdata/stock_cases.json. Any result is committed, so that consumers of
    this repository never need a JVM; this script exists only to refresh them when
    JOLT changes or when a generator is extended.

    JOLT is compiled for a recent JDK, so a JDK 21 or newer is required. The
    transformers themselves come either from <JoltHome>/jolt-core/target/classes
    (preferred, keeps the corpus in step with the checkout you built) or from a
    jolt-community-core jar already installed in the local Maven repository.

    The versions of every dependency come from pom.xml beside this script, not from
    whatever the local repository happens to hold, so that two machines generate the
    same corpus. Maven is therefore required.

.PARAMETER JoltHome
    Path to a jolt-community checkout, i.e. the directory containing jolt-core. 
    Required for -Corpus golden and -Corpus json, which read JOLT's fixtures;
    optional for -Corpus functions, -Corpus dates, -Corpus utils and -Corpus stock, which
    only need the classes or the jar.

.PARAMETER JavaHome
    JDK 21+ home directory. Defaults to JAVA_HOME.

.PARAMETER Out
    Output file. Defaults to <repo root>/testdata/golden.jsonl, functions.jsonl,
    dates.jsonl, utils.jsonl, json.jsonl or stock.jsonl according to -Corpus.

.PARAMETER UseJar
    Use the installed jolt-community-core jar even when the checkout has target/classes.
    Generating both ways and comparing the output is how the corpus is checked for
    reproducibility.

.PARAMETER Corpus
    Which corpus to generate: golden (the default), functions, dates, utils, json or stock.
    -Corpus stock also needs the Go toolchain: it first compiles the synthetic
    mapping tables into specs with ./tools/stockcases, then runs StockGen.

.EXAMPLE
    ./generate.ps1 -JoltHome D:\github\jolt-community

.EXAMPLE
    ./generate.ps1 -Corpus functions -JoltHome D:\github\jolt-community

.EXAMPLE
    ./generate.ps1 -Corpus dates -JoltHome D:\github\jolt-community

.EXAMPLE
    ./generate.ps1 -Corpus utils -JoltHome D:\github\jolt-community

.EXAMPLE
    ./generate.ps1 -Corpus json -JoltHome D:\github\jolt-community

.EXAMPLE
    ./generate.ps1 -Corpus stock -JoltHome D:\github\jolt-community
#>
param(
    [string] $JoltHome,
    [string] $JavaHome = $env:JAVA_HOME,
    [string] $Out,
    [switch] $UseJar,
    [ValidateSet('golden', 'functions', 'dates', 'utils', 'json', 'stock')][string] $Corpus = 'golden'
)

$ErrorActionPreference = 'Stop'
$root = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path

if (-not $JavaHome) {
    throw 'set JAVA_HOME or pass -JavaHome; a JDK 21 or newer is required'
}
$javac = Join-Path $JavaHome 'bin\javac.exe'
$java = Join-Path $JavaHome 'bin\java.exe'
foreach ($exe in @($javac, $java)) {
    if (-not (Test-Path $exe)) { throw "not a JDK: $exe" }
}

$fixtures = $null
if ($Corpus -in @('golden', 'json')) {
    if (-not $JoltHome) {
        throw 'set -JoltHome to a jolt-community checkout; the document corpus is JOLT''s own fixtures'
    }
    $fixtures = Join-Path $JoltHome 'jolt-core\src\test\resources\json'
    if (-not (Test-Path $fixtures)) {
        throw "no JOLT fixtures under $fixtures; is -JoltHome pointing at a jolt-community checkout?"
    }
}

$joltClasses = if ($JoltHome) { Join-Path $JoltHome 'jolt-core\target\classes' } else { $null }
$jsonClasses = if ($JoltHome) { Join-Path $JoltHome 'json-utils\target\classes' } else { $null }

$here = $PSScriptRoot
$srcDir = Join-Path $here 'src\main\java'
$classes = Join-Path $here 'target\classes'
New-Item -ItemType Directory -Force -Path $classes | Out-Null
$classpathFile = Join-Path $here 'target\classpath.txt'

$mvn = Get-Command mvn.cmd -ErrorAction SilentlyContinue
if (-not $mvn) { $mvn = Get-Command mvn -ErrorAction SilentlyContinue }
if (-not $mvn) {
    throw 'Maven 3.9 or newer is required: pom.xml is where the dependency versions live'
}

# Maven resolves the versions in pom.xml, so this classpath and a plain `mvn compile`
# cannot drift apart. The generator is still compiled and run with javac/java, so that
# -JavaHome decides the JDK rather than Maven's own guess.
$previousJavaHome = $env:JAVA_HOME
$env:JAVA_HOME = $JavaHome
$ErrorActionPreference = 'Continue'
& $mvn.Source -q -B -f (Join-Path $here 'pom.xml') -DincludeScope=runtime "-Dmdep.outputFile=$classpathFile" dependency:build-classpath
$mvnExit = $LASTEXITCODE
$ErrorActionPreference = 'Stop'
$env:JAVA_HOME = $previousJavaHome
if ($mvnExit -ne 0) { throw 'mvn dependency:build-classpath failed' }

$entries = @((Get-Content $classpathFile -Raw).Trim() -split ';' | Where-Object { $_ })
if (-not $UseJar) {
    # The checkout wins over the installed jar, so the corpus tracks the code being
    # ported rather than whichever build was published last. json-utils is a module of
    # its own -- jolt-core does not depend on it -- so it has its own target/classes,
    # and JsonGen reads its JsonUtils from there when it is built.
    $checkouts = @()
    if ($joltClasses -and (Test-Path $joltClasses)) {
        $checkouts += $joltClasses
        $entries = @($entries | Where-Object { $_ -notmatch 'jolt-community-core.*\.jar$' })
    }
    if ($jsonClasses -and (Test-Path $jsonClasses)) {
        $checkouts += $jsonClasses
        $entries = @($entries | Where-Object { $_ -notmatch 'json-community-utils.*\.jar$' })
    }
    if ($checkouts.Count -gt 0) { $entries = @($checkouts) + @($entries) }
}
$classpath = $entries -join ';'

if (-not $Out) {
    $name = switch ($Corpus) {
        'golden' { 'golden.jsonl' }
        'functions' { 'functions.jsonl' }
        'dates' { 'dates.jsonl' }
        'utils' { 'utils.jsonl' }
        'json' { 'json.jsonl' }
        'stock' { 'stock.jsonl' }
    }
    $Out = Join-Path $root "testdata\$name"
}

$sources = (Get-ChildItem $srcDir -Recurse -Filter *.java).FullName

# javac and the generator both report through stderr, which PowerShell turns into error
# records; with $ErrorActionPreference = 'Stop' that aborts the script before it can read
# the exit code. Relax it around the two native calls and restore it afterwards.
$ErrorActionPreference = 'Continue'

& $javac -encoding UTF-8 -cp $classpath -d $classes $sources
$javacExit = $LASTEXITCODE
if ($javacExit -ne 0) { throw 'javac failed' }

if ($Corpus -eq 'stock') {
    $stockCases = Join-Path $here 'target\stock-cases.jsonl'
    $stockSource = Join-Path $root 'mapping\testdata\stock_cases.json'
    & go -C $root run ./tools/stockcases -in $stockSource -out $stockCases
    if ($LASTEXITCODE -ne 0) { throw 'stockcases failed' }
}

# Kept as an array in both branches: splatting a single string is not splatting a
# one-element list, and the generator would read the path one character at a time.
$generator = switch ($Corpus) {
    'golden' { 'GoldenGen' }
    'functions' { 'FunctionGen' }
    'dates' { 'DateGen' }
    'utils' { 'UtilsGen' }
    'json' { 'JsonGen' }
    'stock' { 'StockGen' }
}
$generatorArgs = @($Out)
if ($Corpus -in @('golden', 'json')) { $generatorArgs = @($fixtures, $Out) }
if ($Corpus -eq 'stock') { $generatorArgs = @($stockCases, $Out) }

& $java -cp "$classes;$classpath" "io.github.emmansun.golt.goldengen.$generator" @generatorArgs
$generatorExit = $LASTEXITCODE
$ErrorActionPreference = 'Stop'
if ($generatorExit -ne 0) { throw "$generator failed" }

Write-Host "wrote $Out"
