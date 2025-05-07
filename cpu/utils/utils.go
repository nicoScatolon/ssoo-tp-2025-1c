package utils

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"time"
	"strconv"

	"github.com/sisoputnfrba/tp-golang/cpu/globals"
)
// ContextoEjecucion representa el estado actual de un proceso en ejecución
type ContextoEjecucion struct {
	PID int `json:"pid"`
	PC  int `json:"pc"`
}

type Instruccion struct {
	Tipo        string `json:"tipo"`
	Direccion   int    `json:"direccion,omitempty"`
	Tamaño      int    `json:"tamaño,omitempty"`
	Valor       string `json:"valor,omitempty"`
	Dispositivo string `json:"dispositivo,omitempty"`
	TiempoIO    int    `json:"tiempo_io,omitempty"`
}

// EstadoProceso representa el estado actual de un proceso
type EstadoProceso struct {
	PID       int       `json:"pid"`
	Estado    string    `json:"estado"`
	Timestamp time.Time `json:"timestamp"`
}

type Handshake struct {
	Identificador string `json:"nombre"`
	IP     string `json:"ip"`
	Puerto int    `json:"puerto"`
}

var config *globals.Config

// IniciarConfiguracion carga la configuración desde un archivo JSON
func IniciarConfiguracion(filePath string, config interface{}) error {
	configFile, err := os.Open(filePath)
	if err != nil {
		log.Printf("Error al abrir el archivo de configuración: %v", err)
		return err
	}
	defer configFile.Close()

	jsonParser := json.NewDecoder(configFile)
	err = jsonParser.Decode(config)
	if err != nil {
		log.Printf("Error al decodificar el archivo de configuración: %v", err)
		return err
	}

	return nil
}

// ConfigurarLogger configura el logger para el módulo CPU
func ConfigurarLogger() {
	logFile, err := os.OpenFile("cpu.log", os.O_CREATE|os.O_APPEND|os.O_RDWR, 0666)
	if err != nil {
		log.Fatalf("Error al configurar el logger: %v", err)
	}

	multiWriter := io.MultiWriter(os.Stdout, logFile)
	log.SetOutput(multiWriter)
	log.Println("Logger configurado correctamente")
}

// Iniciar configuración CPU
func IniciarConfiguracionCPU() {
	ConfigurarLogger()
	globals.ConfigCPU = &globals.Config{}
	err := IniciarConfiguracion("./configsCPU/config.json", globals.ConfigCPU)
	if err != nil {
		log.Fatalf("Error al cargar la configuración: %v", err)
	}
}

func LevantarServidorHTTP(puerto int, mux *http.ServeMux) {
	go func() {
		if err := http.ListenAndServe(":"+strconv.Itoa(puerto), mux); err != nil {
			log.Fatalf("Error al iniciar servidor HTTP: %s", err.Error())
		}
	}()
}

func EnviarHandshake(ip string, puerto int, handshake Handshake) error {
	body, err := json.Marshal(handshake)
	if err != nil {
		log.Printf("error codificando handshake: %s", err.Error())
		return err
	}

	url := fmt.Sprintf("http://%s:%d/handshake", ip, puerto)
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		log.Printf("error enviando handshake a ip:%s puerto:%d -> %s", ip, puerto, err.Error())
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		log.Printf("respuesta no exitosa del servidor: %s", resp.Status)
		return fmt.Errorf("respuesta no exitosa: %s", resp.Status)
	}

	log.Printf("respuesta del servidor: %s", resp.Status)
	return nil
}
// Realizar Handshake con el Kernel
func RealizarHandshake(identificador string) {
	handshake := Handshake{
		Identificador: identificador,
		IP:     config.IPCpu,
		Puerto: config.PuertoCPU,
	}

	log.Println("Enviando handshake al Kernel...")
	if err := EnviarHandshake(config.IPKernel, config.PuertoKernel, handshake); err != nil {
		log.Fatalf("Error enviando handshake: %s", err)
	}
}

// Manejador de /dispatch - Recibe contexto de ejecución
func HandleDispatch(w http.ResponseWriter, r *http.Request) {
	var ctx ContextoEjecucion
	err := json.NewDecoder(r.Body).Decode(&ctx)
	if err != nil {
		http.Error(w, "Error al recibir contexto", http.StatusBadRequest)
		return
	}
	log.Printf("Recibido proceso PID: %d, PC: %d", ctx.PID, ctx.PC)

	// Iniciar ciclo de ejecución en una goroutine
	go EjecutarProceso(ctx)
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("OK"))
}

// Ciclo principal de ejecución del proceso
func EjecutarProceso(ctx ContextoEjecucion) {
	for {
		instr, err := FetchInstruccion(ctx)
		if err != nil {
			log.Println("Error al obtener instrucción:", err)
			break
		}

		EjecutarInstruccion(instr, &ctx)

		if CheckInterrupt(ctx.PID) {
			EnviarInterrupcionAlKernel(ctx)
			return
		}
	}
}

// Obtener instrucción desde Memoria
func FetchInstruccion(ctx ContextoEjecucion) (*Instruccion, error) {
	url := fmt.Sprintf("http://%s:%d/get-instruction", config.IPMemoria, config.PuertoMemoria)
	body, _ := json.Marshal(map[string]int{
		"pid": ctx.PID,
		"pc":  ctx.PC,
	})
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var instr Instruccion
	json.NewDecoder(resp.Body).Decode(&instr)
	log.Printf("## PID: %d - FETCH - Program Counter: %d", ctx.PID, ctx.PC)
	log.Printf("## PID: %d - Ejecutando: %s - %v", ctx.PID, instr.Tipo, instr)
	return &instr, nil
}

// Decodifica y ejecuta la instrucción
func EjecutarInstruccion(instr *Instruccion, ctx *ContextoEjecucion) {
	switch instr.Tipo {
	case "NOOP":
		time.Sleep(100 * time.Millisecond)
		ctx.PC++
	case "READ":
		direccionFisica := TraducirDireccionLogicaAFisica(ctx.PID, instr.Direccion)
		valor := LeerMemoria(ctx.PID, direccionFisica, instr.Tamaño)
		log.Printf("PID: %d - Acción: LEER - Dirección Física: %d - Valor: %s", ctx.PID, direccionFisica, valor)
		ctx.PC++
	case "WRITE":
		direccionFisica := TraducirDireccionLogicaAFisica(ctx.PID, instr.Direccion)
		EscribirMemoria(ctx.PID, direccionFisica, instr.Valor)
		log.Printf("PID: %d - Acción: ESCRIBIR - Dirección Física: %d - Valor: %s", ctx.PID, direccionFisica, instr.Valor)
		ctx.PC++
	case "GOTO":
		ctx.PC = instr.Direccion // No incrementa PC
	case "IO", "INIT_PROC", "DUMP_MEMORY", "EXIT":
		EnviarSyscallAlKernel(*ctx, instr)
		return
	default:
		log.Printf("Instrucción desconocida: %s", instr.Tipo)
	}
}

// Simulación de traducción de dirección lógica a física
func TraducirDireccionLogicaAFisica(pid int, dirLogica int) int {
	return dirLogica * 64 // ejemplo simple
}

// Lectura de memoria
func LeerMemoria(pid, dirFisica, tam int) string {
	url := fmt.Sprintf("http://%s:%d/read", config.IPMemoria, config.PuertoMemoria)
	body, _ := json.Marshal(map[string]interface{}{
		"pid":  pid,
		"dir":  dirFisica,
		"size": tam,
	})
	resp, _ := http.Post(url, "application/json", bytes.NewBuffer(body))
	defer resp.Body.Close()

	var result map[string]string
	json.NewDecoder(resp.Body).Decode(&result)
	return result["data"]
}

// Escritura en memoria
func EscribirMemoria(pid, dirFisica int, data string) {
	url := fmt.Sprintf("http://%s:%d/write", config.IPMemoria, config.PuertoMemoria)
	body, _ := json.Marshal(map[string]interface{}{
		"pid":  pid,
		"dir":  dirFisica,
		"data": data,
	})
	http.Post(url, "application/json", bytes.NewBuffer(body))
}

// Enviar syscall al Kernel
func EnviarSyscallAlKernel(ctx ContextoEjecucion, instr *Instruccion) {
	url := fmt.Sprintf("http://%s:%d/syscall", config.IPKernel, config.PuertoKernel)
	body, _ := json.Marshal(map[string]interface{}{
		"pid":         ctx.PID,
		"pc":          ctx.PC,
		"instruccion": instr.Tipo,
		"args":        instr,
	})
	http.Post(url, "application/json", bytes.NewBuffer(body))
}

// Verificar interrupciones
func CheckInterrupt(pid int) bool {
	select {
	case <-time.After(100 * time.Millisecond):
		return false
	}
}

// Enviar interrupción al Kernel
func EnviarInterrupcionAlKernel(ctx ContextoEjecucion) {
	url := fmt.Sprintf("http://%s:%d/interrupt", config.IPKernel, config.PuertoKernel)
	body, _ := json.Marshal(map[string]int{
		"pid": ctx.PID,
		"pc":  ctx.PC,
	})
	http.Post(url, "application/json", bytes.NewBuffer(body))
}
