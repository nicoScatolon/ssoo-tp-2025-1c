package globals

type Config struct {
	PortMemory            int     `json:"port_memory"`
	PortKernel            int     `json:"port_kernel"`
	IPMemory              string  `json:"ip_memory"`
	IPKernel              string  `json:"ip_kernel"`
	SchedulerAlgorithm    string  `json:"scheduler_algorithm"`
	ReadyIngressAlgorithm string  `json:"ready_ingress_algorithm"`
	Alpha                 float64 `json:"alpha"`
	InitialEstimate       float64 `json:"inital_estimate"`
	SuspensionTime        int     `json:"suspension_time"`
	LogLevel              string  `json:"log_level"`
}

var ClientConfig *Config
