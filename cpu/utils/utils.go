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

	"github.com/sisoputnfrba/tp-golang/cpu/globals"
)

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
	url := fmt.Sprintf("http://%s:%d/get-instruction", globals.Config.IPMemoria, globals.Config.PuertoMemoria)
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
	url := fmt.Sprintf("http://%s:%d/read", globals.Config.IPMemoria, globals.Config.PuertoMemoria)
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
	url := fmt.Sprintf("http://%s:%d/write", globals.Config.IPMemoria, globals.Config.PuertoMemoria)
	body, _ := json.Marshal(map[string]interface{}{
		"pid":  pid,
		"dir":  dirFisica,
		"data": data,
	})
	http.Post(url, "application/json", bytes.NewBuffer(body))
}

// Enviar syscall al Kernel
func EnviarSyscallAlKernel(ctx ContextoEjecucion, instr *Instruccion) {
	url := fmt.Sprintf("http://%s:%d/syscall", globals.Config.IPKernel, globals.Config.PuertoKernel)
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
	url := fmt.Sprintf("http://%s:%d/interrupt", globals.Config.IPKernel, globals.Config.PuertoKernel)
	body, _ := json.Marshal(map[string]int{
		"pid": ctx.PID,
		"pc":  ctx.PC,
	})
	http.Post(url, "application/json", bytes.NewBuffer(body))
}
