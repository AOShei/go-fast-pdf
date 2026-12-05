# The settings of the garbage collector

Written by `go run ./bench/compare -gc`. Do not edit: run it again.

The library leaves the settings of Go's garbage collector alone: they are the program's, for the whole
process. A program that has memory to spare can set GOGC higher than 100 (the environment variable, or
debug.SetGCPercent), so that the collector runs less often, and spend less time collecting; or set a
memory limit (GOMEMLIMIT, or debug.SetMemoryLimit). This is what each setting costs and gives here.

| Setting | One worker: time | memory | 24 workers: time | memory | 24 documents at once: time | memory |
|---|---:|---:|---:|---:|---:|---:|
| `GOGC=100` (default) | 57.4 ms | 32 MB | 18.6 ms | 64 MB | 155 ms | 606 MB |
| `GOGC=200` | 52.0 ms (-9%) | 46 MB (+42%) | 15.6 ms (-16%) | 128 MB (+98%) | 131 ms (-16%) | 1,159 MB (+91%) |
| `GOGC=400` | 49.2 ms (-14%) | 59 MB (+81%) | 14.9 ms (-20%) | 153 MB (+137%) | 126 ms (-19%) | 2,137 MB (+253%) |

Time is the best run; memory is the most the process had resident, the median of 5 processes. Measured on AMD Ryzen 9 9900X 12-Core Processor (24 threads, linux/amd64) with go1.27.3-X:nodwarf5, 2026-12-05;
what each workload reads, the processor time and the number of collections are in [bench/gc.md](gc.md).

## What is read

- **One document at a time, one worker**: the documents of the comparison in the README, one after another, each read with one worker (Options.Workers 1); 8 documents, 530 pages, 9.7 MB.
- **One document at a time, 24 workers**: the same documents, each read with 24 workers, one for each processor; 8 documents, 530 pages, 9.7 MB.
- **24 documents at once, one worker each**: the tuning set of the public corpus, 24 documents at once, each read with one worker: a batch, damaged files included; 1,089 documents, 4,532 pages, 191.3 MB.

Each setting is measured in processes of its own, started with GOGC and GOMEMLIMIT set and nothing else
changed; the settings take turns. A process reads every document of the workload and makes its text, as
the comparison does, and lets each document go when it is done; it does this again until its runs are
done. The time is the best run of all the processes of a setting.

## Each workload

- Processor time is that of the best run, on every processor together.
- Collections is the number of collections in the best run.
- Memory is the most that a process had resident over all its runs: the median of the processes, then the
  least and the most of them. It differs from one process to the next by which documents happen to be
  read at the same time, and by when the collector happens to run.

### One document at a time, one worker

| Setting | Time | Pages per second | Processor time | Collections | Most memory | Least and most |
|---|---:|---:|---:|---:|---:|---:|
| GOGC=100 (the default) | 57.4 ms | 9,239 | 75.3 ms | 12 | 32 MB | 32 MB to 34 MB |
| GOGC=200 | 52.0 ms | 10,190 | 56.7 ms | 4 | 46 MB | 45 MB to 48 MB |
| GOGC=400 | 49.2 ms | 10,764 | 51.9 ms | 2 | 59 MB | 58 MB to 63 MB |

### One document at a time, 24 workers

| Setting | Time | Pages per second | Processor time | Collections | Most memory | Least and most |
|---|---:|---:|---:|---:|---:|---:|
| GOGC=100 (the default) | 18.6 ms | 28,455 | 107 ms | 6 | 64 MB | 57 MB to 76 MB |
| GOGC=200 | 15.6 ms | 33,902 | 97.6 ms | 1 | 128 MB | 120 MB to 140 MB |
| GOGC=400 | 14.9 ms | 35,531 | 81.9 ms | 0 | 153 MB | 134 MB to 193 MB |

### 24 documents at once, one worker each

| Setting | Time | Pages per second | Processor time | Collections | Most memory | Least and most |
|---|---:|---:|---:|---:|---:|---:|
| GOGC=100 (the default) | 155 ms | 29,980 | 2,206 ms | 13 | 606 MB | 564 MB to 625 MB |
| GOGC=200 | 131 ms | 35,590 | 1,830 ms | 2 | 1,159 MB | 1,006 MB to 1,210 MB |
| GOGC=400 | 126 ms | 36,893 | 1,749 ms | 1 | 2,137 MB | 1,862 MB to 2,611 MB |

24 of the 1,089 documents end in an error (the corpus has damaged files on purpose); the time they take counts.

## What to make of it

- A higher GOGC lets the heap grow further between collections: GOGC=200 lets it grow to three times what
  is live, 400 to five times, where 100 lets it double. It gives the most where many goroutines make
  garbage at once: many workers, or many documents at once. With one worker, the collector already works
  on the other processors beside it, and a higher setting gives less.
- The memory is that of these documents. A larger document, or more of them at once, takes more, and the
  higher settings multiply that too; a memory limit (GOMEMLIMIT) keeps a high GOGC from going past what
  the machine has.
- A time that another job on the machine disturbed is too long, never too short; the best of the runs is
  the one disturbed least.
