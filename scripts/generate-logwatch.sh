#!/bin/bash
#
# Logwatch Generation Script for Cron
#
# This script generates logwatch reports and is designed to run via cron as root.
# It does NOT use sudo - it should be run directly as root by cron.
#
# Usage:
#   ./scripts/generate-logwatch.sh [output_path] [detail_level] [range]
#
# Arguments:
#   output_path  - Path where logwatch output will be saved (default: /tmp/logwatch-output.txt)
#   detail_level - Detail level: 0-10 (default: 0, where 0=minimal, 10=maximum detail)
#   range        - Time range: yesterday, today, all (default: yesterday)
#
# Example crontab entry (runs daily at 2:00 AM as root):
#   0 2 * * * /path/to/logwatch-ai/scripts/generate-logwatch.sh
#
# To install:
#   sudo crontab -e
#   Add the line above with correct path
#

set -e -o pipefail  # Exit on error and preserve command failures in pipelines

# Default configuration
OUTPUT_PATH="${1:-/tmp/logwatch-output.txt}"
DETAIL_LEVEL="${2:-0}"
RANGE="${3:-yesterday}"
SCRIPT_NAME="$(basename "$0")"

# Validate OUTPUT_PATH: reject relative paths and '..' components so a crafted
# argument in a cron entry cannot write the logwatch report to arbitrary
# filesystem locations (this script is documented to run as root).
if [[ "$OUTPUT_PATH" != /* ]]; then
    echo "ERROR: OUTPUT_PATH must be an absolute path (got: $OUTPUT_PATH)"
    exit 1
fi
if [[ "$OUTPUT_PATH" == *".."* ]]; then
    echo "ERROR: OUTPUT_PATH must not contain '..' components (got: $OUTPUT_PATH)"
    exit 1
fi
case "$OUTPUT_PATH" in
    /tmp/*|/opt/logwatch-ai/*|/var/log/*) ;;
    *)
        echo "ERROR: OUTPUT_PATH must be under /tmp/, /opt/logwatch-ai/, or /var/log/ (got: $OUTPUT_PATH)"
        exit 1
        ;;
esac

# Validate detail level (must be 0-10)
if ! [[ "$DETAIL_LEVEL" =~ ^[0-9]+$ ]] || [ "$DETAIL_LEVEL" -lt 0 ] || [ "$DETAIL_LEVEL" -gt 10 ]; then
    echo "ERROR: Detail level must be a number between 0 and 10 (got: $DETAIL_LEVEL)"
    exit 1
fi

# Validate range against the set logwatch accepts. An unvalidated positional
# argument would otherwise be forwarded verbatim to `logwatch --range`.
case "$RANGE" in
    yesterday|today|all|help) ;;
    *)
        echo "ERROR: Range must be one of: yesterday, today, all, help (got: $RANGE)"
        exit 1
        ;;
esac

# Auto-detect logwatch location
if [ -f "/opt/local/bin/logwatch" ]; then
    LOGWATCH_BIN="/opt/local/bin/logwatch"  # macOS (MacPorts)
elif [ -f "/usr/sbin/logwatch" ]; then
    LOGWATCH_BIN="/usr/sbin/logwatch"  # Linux
else
    LOGWATCH_BIN=$(command -v logwatch 2>/dev/null || echo "")
fi

# Logging function (logs to syslog for cron)
log() {
    echo "[$(date +'%Y-%m-%d %H:%M:%S')] $SCRIPT_NAME: $*"
    logger -t "$SCRIPT_NAME" "$*" 2>/dev/null || true
}

log "Starting logwatch generation"
log "Configuration: output=$OUTPUT_PATH, detail=$DETAIL_LEVEL, range=$RANGE"

# Check if logwatch is installed
if [ -z "$LOGWATCH_BIN" ] || [ ! -f "$LOGWATCH_BIN" ]; then
    log "ERROR: logwatch is not installed or not found"
    if [[ "$OSTYPE" == "darwin"* ]]; then
        log "Install with: port install logwatch (macOS)"
    else
        log "Install with: apt-get install logwatch (Debian/Ubuntu) or yum install logwatch (RHEL/CentOS)"
    fi
    exit 1
fi

# Check if running as root
if [ "$EUID" -ne 0 ]; then
    log "WARNING: Not running as root. Logwatch may not have access to all log files."
    log "For cron, add to root crontab: sudo crontab -e"
fi

# Create output directory if it doesn't exist
OUTPUT_DIR=$(dirname "$OUTPUT_PATH")
if [ ! -d "$OUTPUT_DIR" ]; then
    log "Creating output directory: $OUTPUT_DIR"
    mkdir -p "$OUTPUT_DIR"
fi

# Keep the report and PAM input in a private directory until publication.
WORK_DIR=$(mktemp -d /tmp/logwatch-ai-report.XXXXXXXXXXXXXXXX)
trap '
    find "$WORK_DIR" -maxdepth 1 -type f -delete
    rmdir -- "$WORK_DIR"
' EXIT

publish_file() {
    # Publish to the literal pathname even when an existing name is a directory.
    # Stage on the destination filesystem if the report lives on another mount.
    /usr/bin/perl -MFile::Basename=dirname -MFile::Copy=copy -MFile::Temp=tempdir -e '
        my ($source, $destination) = @ARGV;
        exit if rename($source, $destination);
        die "Cannot publish $destination: $!\n" unless $!{EXDEV};

        umask 077;
        my $dir = tempdir(".logwatch-publish.XXXXXXXX", DIR => dirname($destination), CLEANUP => 1);
        my $staged = "$dir/output";
        my $mode = (stat $source)[2] & 0777;
        copy($source, $staged) or die "Cannot stage $destination: $!\n";
        chmod($mode, $staged) or die "Cannot set permissions on $staged: $!\n";
        rename($staged, $destination) or die "Cannot publish $destination: $!\n";
    ' -- "$1" "$2"
}

publish_pam_evidence() {
    # Log only fixed stage names and a count. A failure here leaves the
    # report available for analysis with all unattributed rows intact.
    PAM_STATE=not_root
    [[ "$EUID" -eq 0 ]] || return 1
    PAM_STATE=unsupported_range
    [[ "$RANGE" == today || "$RANGE" == yesterday ]] || return 1
    PAM_STATE=no_capture
    [[ -f "$WORK_DIR/pam-input" ]] || return 1
    PAM_STATE=no_opens
    [[ -s "$WORK_DIR/pam-input" ]] || return 1

    local day year month day_of_month start end digest
    PAM_STATE=invalid_window
    day=$(LC_ALL=C awk 'NR <= 20 && /^[[:space:]]*\( [0-9][0-9][0-9][0-9]-[A-Za-z][A-Za-z][A-Za-z]-[0-9][0-9] \)[[:space:]]*$/ { print $2; exit }' "$WORK_DIR/report") || return 1
    [[ -n "$day" ]] || return 1
    IFS=- read -r year month day_of_month <<< "$day"
    start=$(LC_ALL=C date -d "$day_of_month $month $year 00:00:00" +%s) || return 1
    end=$(LC_ALL=C date -d "$day_of_month $month $year 00:00:00 1 day" +%s) || return 1
    PAM_STATE=staging_failed
    PAM_ROWS=$(awk 'END { print NR }' "$WORK_DIR/pam-input") || return 1
    printf '\nLogwatch AI PAM evidence: %s\n' "$(basename "$WORK_DIR")" >> "$WORK_DIR/report" || return 1
    digest=$(sha256sum "$WORK_DIR/report" | awk '{print $1}') || return 1
    (
        # Open the capture after setting the private mask, regardless of cron defaults.
        umask 077 || exit 1
        exec > "$WORK_DIR/pam-evidence" || exit 1
        # A default ACL can override the mask. Require private access before writing.
        chmod 0600 "$WORK_DIR/pam-evidence" || exit 1
        printf 'logwatch-ai-pam-v1 %s %s %s %s\n' "$digest" "$day" "$start" "$end" &&
            cat "$WORK_DIR/pam-input"
    ) || return 1
    PAM_STATE=publish_failed
    publish_file "$WORK_DIR/pam-evidence" "$OUTPUT_PATH.pam-evidence"
}

# Generate logwatch report
log "Generating logwatch report with $LOGWATCH_BIN..."
if LOGWATCH_AI_PAM_CAPTURE_DIR="$WORK_DIR" "$LOGWATCH_BIN" \
    --output file \
    --filename "$WORK_DIR/report" \
    --format text \
    --detail "$DETAIL_LEVEL" \
    --range "$RANGE" 2>&1 | while read -r line; do
        log "logwatch: $line"
    done; then

    log "Logwatch report generated successfully"

    if publish_pam_evidence; then
        log "Published evidence for PAM session correlation records=$PAM_ROWS"
    else
        log "PAM evidence unavailable result=$PAM_STATE"
    fi
    # Set permissions so the analyzer can read it (owner+group readable, not world-readable)
    if chmod 640 "$WORK_DIR/report" 2>/dev/null; then
        log "File permissions set to 640"
    else
        log "WARNING: Failed to set file permissions on $OUTPUT_PATH"
    fi
    publish_file "$WORK_DIR/report" "$OUTPUT_PATH"

    # Log file size for monitoring
    if [[ "$OSTYPE" == "darwin"* ]]; then
        FILE_SIZE=$(stat -f%z "$OUTPUT_PATH" 2>/dev/null || echo "unknown")
    else
        FILE_SIZE=$(stat -c%s "$OUTPUT_PATH" 2>/dev/null || echo "unknown")
    fi

    log "Report size: $FILE_SIZE bytes"
    log "Report location: $OUTPUT_PATH"
    log "Logwatch generation completed successfully"
    exit 0

else
    EXIT_CODE=$?
    log "ERROR: Logwatch generation failed with exit code $EXIT_CODE"
    exit 1
fi
