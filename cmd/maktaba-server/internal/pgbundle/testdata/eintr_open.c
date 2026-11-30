/*
 * eintr_open.c: a macOS interposer (DYLD_INSERT_LIBRARIES) that makes open() fail with EINTR,
 * the way macOS does when an open() sleeps (a vnode table at kern.maxvnodes) and a signal
 * lands: TestRealOpenEINTR (real_eintr_test.go) runs the bundled PostgreSQL 18 under it.
 *
 * An open() of a path containing one of EINTR_OPEN_MATCH's ':'-separated substrings fails
 * with EINTR EINTR_OPEN_TIMES times in a row, then one goes through, then the next
 * EINTR_OPEN_TIMES fail again, and so on (per process: postgres forks each backend). Each
 * EINTR it returns is appended to EINTR_OPEN_LOG as "<pid> <path>\n", so the test can prove
 * the opens it cares about (pg_wal/, base/) were interrupted. Without EINTR_OPEN_MATCH it
 * interrupts nothing; with EINTR_OPEN_ARM, only while that file exists (so a server can start
 * cleanly and be interrupted later).
 *
 * Build: cc -dynamiclib -o eintr_open.dylib eintr_open.c
 * The interposer's own calls to open() reach the real one (dyld does not interpose the
 * interposing image). A hardened-runtime binary ignores DYLD_INSERT_LIBRARIES: the test runs
 * an unsigned or ad hoc signed payload (CI's).
 */
#include <errno.h>
#include <fcntl.h>
#include <stdarg.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/types.h>
#include <unistd.h>

static int pending = -1;	/* EINTRs still to return before one open goes through */

static int
matches(const char *path)
{
	const char *list = getenv("EINTR_OPEN_MATCH");
	const char *arm = getenv("EINTR_OPEN_ARM");
	char		buf[1024];
	char	   *save = NULL;

	if (path == NULL || list == NULL || *list == '\0' || strlen(list) >= sizeof(buf))
		return 0;
	if (arm != NULL && *arm != '\0' && access(arm, F_OK) != 0)
		return 0;
	strcpy(buf, list);
	for (char *tok = strtok_r(buf, ":", &save); tok != NULL; tok = strtok_r(NULL, ":", &save))
		if (*tok != '\0' && strstr(path, tok) != NULL)
			return 1;
	return 0;
}

static void
record(const char *path)
{
	const char *log = getenv("EINTR_OPEN_LOG");
	char		line[1200];
	int			fd, n;

	if (log == NULL || *log == '\0')
		return;
	fd = open(log, O_WRONLY | O_APPEND | O_CREAT, 0644);
	if (fd < 0)
		return;
	n = snprintf(line, sizeof(line), "%d %s\n", (int) getpid(), path);
	if (n > 0)
		(void) write(fd, line, (size_t) n < sizeof(line) ? (size_t) n : sizeof(line) - 1);
	close(fd);
}

static int
eintr_open(const char *path, int flags, ...)
{
	mode_t		mode = 0;

	if (flags & O_CREAT)
	{
		va_list		ap;

		va_start(ap, flags);
		mode = (mode_t) va_arg(ap, int);
		va_end(ap);
	}
	if (matches(path))
	{
		const char *t = getenv("EINTR_OPEN_TIMES");
		int			times = t ? atoi(t) : 1;

		if (pending < 0)
			pending = times;
		if (pending > 0)
		{
			pending--;
			record(path);
			errno = EINTR;
			return -1;
		}
		pending = times;		/* this one goes through; the next ones fail again */
	}
	return open(path, flags, mode);
}

__attribute__((used)) static struct
{
	const void *replacement;
	const void *replacee;
}			interposers[] __attribute__((section("__DATA,__interpose"))) = {
	{(const void *) (unsigned long) &eintr_open, (const void *) (unsigned long) &open},
};
