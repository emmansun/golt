#requires -Version 5.1
<#
.SYNOPSIS
    Regenerates testdata/golden.jsonl from a JOLT checkout.

.DESCRIPTION
    Compiles GoldenGen.java against the reference JOLT implementation and runs it
    over JOLT's own test fixtures. The result is committed, so that consumers of
    this repository never need a JVM; this script exists only to refresh it when
    JOLT changes or when the generator itself is extended.

    JOLT is compiled for a recent JDK, so a JDK 21 or newer is required. The
    transformers themselves come either from <JoltHome>/jolt-core/target/classes
    (preferred, keeps the corpus in step with the checkout you built) or from a
    jolt-community-core jar already installed in the local Maven repository.

    The versions of every dependency come from pom.xml beside this script, not from
    whatever the local repository happens to hold, so that two machines generate the
    same corpus. Maven is therefore required.

.PARAMETER JoltHome
    Path to a jolt-community checkout, i.e. the directory containing jolt-core.

.PARAMETER JavaHome
    JDK 21+ home directory. Defaults to JAVA_HOME.

.PARAMETER Out
    Output file. Defaults to <repo root>/testdata/golden.jsonl.

.PARAMETER UseJar
    Use the installed jolt-community-core jar even when the checkout has target/classes.
    Generating both ways and comparing the output is how the corpus is checked for
    reproducibility.

.EXAMPLE
    ./generate.ps1 -JoltHome D:\github\jolt-community
#>
param(
    [Parameter(Mandatory = $true)][string] $JoltHome,
    [string] $JavaHome = $env:JAVA_HOME,
    [string] $Out,
    [switch] $UseJar
)

$ErrorActionPreference = 'Stop'

if (-not $JavaHome) {
    throw 'set JAVA_HOME or pass -JavaHome; a JDK 21 or newer is required'
}
$javac = Join-Path $JavaHome 'bin\javac.exe'
$java = Join-Path $JavaHome 'bin\java.exe'
foreach ($exe in @($javac, $java)) {
    if (-not (Test-Path $exe)) { throw "not a JDK: $exe" }
}

$fixtures = Join-Path $JoltHome 'jolt-core\src\test\resources\json'
if (-not (Test-Path $fixtures)) {
    throw "no JOLT fixtures under $fixtures; is -JoltHome pointing at a jolt-community checkout?"
}

$joltClasses = Join-Path $JoltHome 'jolt-core\target\classes'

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
if (-not $UseJar -and (Test-Path $joltClasses)) {
    # The checkout wins over the installed jar, so the corpus tracks the code being
    # ported rather than whichever build was published last.
    $entries = @($joltClasses) + @($entries | Where-Object { $_ -notmatch 'jolt-community-core.*\.jar$' })
}
$classpath = $entries -join ';'

if (-not $Out) {
    $Out = Join-Path (Resolve-Path (Join-Path $here '..\..')).Path 'testdata\golden.jsonl'
}

$sources = (Get-ChildItem $srcDir -Recurse -Filter *.java).FullName

# javac and the generator both report through stderr, which PowerShell turns into error
# records; with $ErrorActionPreference = 'Stop' that aborts the script before it can read
# the exit code. Relax it around the two native calls and restore it afterwards.
$ErrorActionPreference = 'Continue'

& $javac -encoding UTF-8 -cp $classpath -d $classes $sources
$javacExit = $LASTEXITCODE
if ($javacExit -ne 0) { throw 'javac failed' }

& $java -cp "$classes;$classpath" io.github.emmansun.golt.goldengen.GoldenGen $fixtures $Out
$generatorExit = $LASTEXITCODE
$ErrorActionPreference = 'Stop'
if ($generatorExit -ne 0) { throw 'GoldenGen failed' }

Write-Host "wrote $Out"
