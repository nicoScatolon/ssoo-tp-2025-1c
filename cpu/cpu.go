package main

import (
	"log"
	"net/http"
	"os"

	"github.com/sisoputnfrba/tp-golang/cpu/globals"
	"github.com/sisoputnfrba/tp-golang/cpu/utils"
	//"github.com/sisoputnfrba/tp-golang/utils/connectionUtils"
)

var config *globals.Config

func main() {
	utils.IniciarConfiguracionCPU()
	puerto := config.PuertoCPU

	// Verificar que se haya pasado el identificador como argumento
	if len(os.Args) < 2 {
		log.Fatalln("Debe indicar un Identificador CPU.")
	}
	identificadorCPU := os.Args[1]

	log.Println("IO iniciado")

	mux := http.NewServeMux()
	
	/*
	log.Println("Intentando conectar con el Kernel...")
	connectionUtils.EnviarMensaje(config.IPKernel, config.PuertoKernel, "Hola Kernel, Soy el Modulo de CPU")

	log.Println("Intentando conectar con la Memoria...")
	connectionUtils.EnviarMensaje(config.IPMemoria, config.PuertoMemoria, "Hola Memoria, Soy el Modulo de CPU")
	*/
	// Iniciar servidor HTTP para recibir mensajes
	//http.HandleFunc("/mensaje", connectionUtils.RecibirMensaje)
	http.HandleFunc("/dispatch", utils.HandleDispatch)
	
	log.Printf("CPU escuchando en el puerto %d\n", puerto)
	utils.RealizarHandshake(identificadorCPU)
	
	utils.LevantarServidorHTTP(puerto, mux)	
}
