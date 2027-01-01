package com.example.perf.scenarios

import io.gatling.core.Predef._
import io.gatling.core.structure.{ChainBuilder, ScenarioBuilder}
import com.example.perf.cases._

object DefaultScenario {
  def apply(): ScenarioBuilder = new DefaultScenario().scn
}

class DefaultScenario {

  val chain: ChainBuilder = exec(DefaultActions.healthCheck)

  val scn: ScenarioBuilder = scenario("Default Scenario")
    .exec(AuthActions.authorize)
    .exec(chain)

}
