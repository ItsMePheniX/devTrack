import { Link } from '@tanstack/react-router'
import { AuthLayout } from './AuthLayout'
import { useFinishAuth } from './LoginPage'
import { OAuthButtons } from './OAuthButtons'
import { safeRedirect } from './redirect'
import { RegisterForm } from './RegisterForm'

export function RegisterPage({ redirectTo }: { redirectTo?: string }) {
  const finish = useFinishAuth(redirectTo)
  return (
    <AuthLayout
      title="Create your account"
      footer={<>Have an account? <Link to="/login" search={{ redirect: redirectTo }} className="text-link hover:underline">Log in</Link></>}
    >
      <OAuthButtons next={safeRedirect(redirectTo)} />
      <div className="mt-3">
        <RegisterForm onSuccess={finish} />
      </div>
    </AuthLayout>
  )
}
