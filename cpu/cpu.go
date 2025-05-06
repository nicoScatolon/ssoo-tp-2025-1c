package main

import (
	"log"
	"net/http"
	"strconv"

	"github.com/sisoputnfrba/tp-golang/cpu/globals"
	"github.com/sisoputnfrba/tp-golang/cpu/utils"
	"github.com/sisoputnfrba/tp-golang/utils/connectionUtils"
)

var config globals.Config

func main() {
	err := connectionUtils.IniciarConfiguracion("./configsCPU/config.json", &config)
	if err != nil {
		log.Fatalf("Error al cargar la configuración: %v", err)
	}
	utils.ConfigurarLogger()

	log.Println("Intentando conectar con el Kernel...")
	connectionUtils.EnviarMensaje(config.IPKernel, config.PuertoKernel, "Hola Kernel, Soy el Modulo de CPU")

	log.Println("Intentando conectar con la Memoria...")
	connectionUtils.EnviarMensaje(config.IPMemoria, config.PuertoMemoria, "Hola Memoria, Soy el Modulo de CPU")

	// Iniciar servidor HTTP para recibir mensajes
	http.HandleFunc("/mensaje", connectionUtils.RecibirMensaje)
	http.HandleFunc("/dispatch", utils.HandleDispatch)

	log.Printf("Módulo CPU iniciado en el puerto %d\n", config.PuertoCPU)
	log.Fatal(http.ListenAndServe(":"+strconv.Itoa(config.PuertoCPU), nil))
}
