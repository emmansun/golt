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

.PARAMETER JoltHome
    Path to a jolt-community checkout, i.e. the directory containing jolt-core.

.PARAMETER JavaHome
    JDK 21+ home directory. Defaults to JAVA_HOME.

.PARAMETER Repository
    Local Maven repository. Defaults to ~/.m2/repository.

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
    [string] $Repository = (Join-Path $env:USERPROFILE '.m2\repository'),
    [string] $Out,
    [switch] $UseJar
)

$ErrorActionPreference = 'Stop'

function Resolve-Artifact {
    param(
        [Parameter(Mandatory = $true)][string] $GroupPath,
        [Parameter(Mandatory = $true)][string] $ArtifactId
    )
    $dir = Join-Path $Repository (Join-Path $GroupPath $ArtifactId)
    if (-not (Test-Path $dir)) {
        throw "not found in the local Maven repository: $GroupPath/$ArtifactId. Build jolt-community first (mvn install)."
    }
    $versions = Get-ChildItem $dir -Directory | Where-Object { $_.Name -notmatch '^\.' }
    if (-not $versions) {
        throw "no versions under $dir. Build jolt-community first (mvn install)."
    }
    $picked = $versions |
        Sort-Object -Property @{ Expression = { try { [version]$_.Name } catch { [version]'0.0' } } } -Descending |
        Select-Object -First 1
    $jar = Get-ChildItem $picked.FullName -Filter *.jar |
        Where-Object { $_.Name -notmatch 'sources|javadoc' } |
        Select-Object -First 1
    if (-not $jar) {
        throw "no jar under $($picked.FullName)"
    }
    Write-Verbose "using $($jar.Name)"
    return $jar.FullName
}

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
if ($UseJar -or -not (Test-Path $joltClasses)) {
    $jolt = Resolve-Artifact 'io\github\jolt-community\jolt' 'jolt-community-core'
} else {
    $jolt = $joltClasses
}

$deps = @(
    $jolt
    (Resolve-Artifact 'com\fasterxml\jackson\core' 'jackson-databind')
    (Resolve-Artifact 'com\fasterxml\jackson\core' 'jackson-core')
    (Resolve-Artifact 'com\fasterxml\jackson\core' 'jackson-annotations')
    (Resolve-Artifact 'org\apache\commons' 'commons-lang3')
    (Resolve-Artifact 'jakarta\inject' 'jakarta.inject-api')
)
$classpath = $deps -join ';'

$here = $PSScriptRoot
$srcDir = Join-Path $here 'src\main\java'
$classes = Join-Path $here 'target\classes'
New-Item -ItemType Directory -Force -Path $classes | Out-Null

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
