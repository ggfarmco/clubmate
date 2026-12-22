import Darwin
import Foundation

public enum ProcessStart {
    static let longest: TimeInterval = 600

    public static func date(pid: pid_t = getpid()) -> Date? {
        var info = kinfo_proc()
        var size = MemoryLayout<kinfo_proc>.stride
        var name = [CTL_KERN, KERN_PROC, KERN_PROC_PID, pid]
        guard sysctl(&name, UInt32(name.count), &info, &size, nil, 0) == 0, size > 0 else { return nil }
        let start = info.kp_proc.p_starttime
        guard start.tv_sec > 0 else { return nil }
        return Date(timeIntervalSince1970: TimeInterval(start.tv_sec) + TimeInterval(start.tv_usec) / 1_000_000)
    }

    public static func elapsed(since start: Date, to end: Date) -> Double? {
        let seconds = end.timeIntervalSince(start)
        guard (0...longest).contains(seconds) else { return nil }
        return seconds * 1000
    }
}
