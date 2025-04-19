package main

import (
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/sisoputnfrba/tp-golang/cpu/globals"
	"github.com/sisoputnfrba/tp-golang/cpu/utils"
	"github.com/sisoputnfrba/tp-golang/utils/connectionUtils"
)

var config globals.Config

// Función principal del módulo CPU
func main() {
	// Inicializar configuración
	err := connectionUtils.IniciarConfiguracion("./configsCPU/config.json", &config)
	if err != nil {
		log.Fatalf("Error al cargar la configuración: %v", err)
	}

	utils.ConfigurarLogger()

	// Conexión inicial con el Kernel
	log.Println("Intentando conectar con el Kernel...")
	connectionUtils.EnviarMensaje(config.IPKernel, config.PuertoKernel, "Hola Kernel, Soy el Modulo de CPU")

	// Conexión inicial con la Memoria
	log.Println("Intentando conectar con la Memoria...")
	connectionUtils.EnviarMensaje(config.IPMemoria, config.PuertoMemoria, "Hola Memoria, Soy el Modulo de CPU")

	// Iniciar servidor HTTP para recibir mensajes
	http.HandleFunc("/mensaje", connectionUtils.RecibirMensaje)
	http.HandleFunc("/ejecutar", EjecutarInstruccion)
	http.HandleFunc("/contexto", ObtenerContextoEjecucion)

	log.Printf("Módulo CPU iniciado en el puerto %d\n", config.PuertoCPU)
	log.Fatal(http.ListenAndServe(":"+strconv.Itoa(config.PuertoCPU), nil))
}

// EjecutarInstruccion recibe una instrucción desde el Kernel y la ejecuta
func EjecutarInstruccion(w http.ResponseWriter, r *http.Request) {
	var contexto globals.ContextoEjecucion
	err := json.NewDecoder(r.Body).Decode(&contexto)
	if err != nil {
		http.Error(w, "Error al decodificar el contexto de ejecución", http.StatusBadRequest)
		return
	}

	log.Printf("Ejecutando instrucción para PID: %d, PC: %d", contexto.PID, contexto.PC)

	// Simular la ejecución de la instrucción
	time.Sleep(500 * time.Millisecond)

	// Notificar al Kernel que la instrucción fue ejecutada
	err = connectionUtils.EnviarMensaje(config.IPKernel, config.PuertoKernel, "Instrucción ejecutada por CPU")
	if err != nil {
		log.Printf("Error al notificar al Kernel: %v", err)
		http.Error(w, "Error al notificar al Kernel", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
	w.Write([]byte("Instrucción ejecutada"))
}

// ObtenerContextoEjecucion devuelve el estado actual del proceso en ejecución
func ObtenerContextoEjecucion(w http.ResponseWriter, r *http.Request) {
	var solicitud globals.ContextoEjecucion
	err := json.NewDecoder(r.Body).Decode(&solicitud)
	if err != nil {
		http.Error(w, "Error al decodificar la solicitud", http.StatusBadRequest)
		return
	}

	// Simular obtención del contexto
	contexto := globals.ContextoEjecucion{
		PID: solicitud.PID,
		PC:  solicitud.PC + 1, // Incrementar el PC
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(contexto)
}
