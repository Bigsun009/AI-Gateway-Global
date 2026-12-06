package toolchain

func checkedJobUsage(user, kernel int64, total, active, terminated uint32, read, write, other uint64) *JobUsage {
	if user < 0 || kernel < 0 || total == 0 || active != 0 || terminated > total {
		return nil
	}
	return &JobUsage{CPUTime100ns: uint64(user) + uint64(kernel), TotalProcesses: total, LimitTerminatedProcesses: terminated, ReadBytes: read, WriteBytes: write, OtherBytes: other}
}
